// Command drive runs the orders binary as a few "pods", sends them traffic
// that hits its bugs, and writes what they print as log exports. The text
// of every line is what the program really printed, stamped with the time it
// was read. The pod names and the kubectl, CRI and Docker wrappers are added
// here, following those formats, because no cluster was used.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

type line struct {
	pod, stream, text string
	when              time.Time
}

type recorder struct {
	mu    sync.Mutex
	lines []line
}

func (r *recorder) read(pod, stream string, rd io.Reader, done *sync.WaitGroup) {
	defer done.Done()
	sc := bufio.NewScanner(rd)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		r.mu.Lock()
		r.lines = append(r.lines, line{pod: pod, stream: stream, text: sc.Text(), when: time.Now().UTC()})
		r.mu.Unlock()
	}
}

type pod struct {
	name   string
	port   int
	cmd    *exec.Cmd
	wg     sync.WaitGroup
	exited chan struct{}
}

func start(rec *recorder, bin, name string, port int) *pod {
	p := &pod{name: name, port: port, exited: make(chan struct{})}
	p.cmd = exec.Command(bin, "-addr", fmt.Sprintf("127.0.0.1:%d", port))
	stdout, _ := p.cmd.StdoutPipe()
	stderr, _ := p.cmd.StderrPipe()
	if err := p.cmd.Start(); err != nil {
		log.Fatal(err)
	}
	p.wg.Add(2)
	go rec.read(name, "stdout", stdout, &p.wg)
	go rec.read(name, "stderr", stderr, &p.wg)
	go func() { p.wg.Wait(); p.cmd.Wait(); close(p.exited) }()
	for i := 0; i < 100; i++ {
		if resp, err := http.Get(p.url("/healthz")); err == nil {
			resp.Body.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return p
}

func (p *pod) url(path string) string { return fmt.Sprintf("http://127.0.0.1:%d%s", p.port, path) }

func (p *pod) get(path string) {
	resp, err := http.Get(p.url(path))
	if err == nil {
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	time.Sleep(15 * time.Millisecond)
}

func (p *pod) post(path, body string) {
	resp, err := http.Post(p.url(path), "text/plain", strings.NewReader(body))
	if err == nil {
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	time.Sleep(15 * time.Millisecond)
}

// traffic sends good requests, with bad ones mixed in when bad is set.
func (p *pod) traffic(n int, bad bool) {
	for i := 0; i < n; i++ {
		p.get(fmt.Sprintf("/orders/%d", 1001+i%25))
		if i%5 == 0 {
			p.get("/orders")
		}
		if bad && i%4 == 3 {
			p.get(fmt.Sprintf("/orders/%d", 9000+i))
			p.get("/orders?page=7")
		}
	}
}

func (p *pod) hammer() {
	var wg sync.WaitGroup
	for g := 0; g < 64; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 400; i++ {
				select {
				case <-p.exited:
					return
				default:
				}
				resp, err := http.Get(p.url("/stats"))
				if err != nil {
					return
				}
				resp.Body.Close()
			}
		}()
	}
	wg.Wait()
}

func (p *pod) stop() {
	select {
	case <-p.exited:
	default:
		p.cmd.Process.Signal(syscall.SIGTERM)
		<-p.exited
	}
}

func (p *pod) waitExit() {
	select {
	case <-p.exited:
	case <-time.After(5 * time.Second):
		p.stop()
	}
}

func main() {
	bin := flag.String("bin", "", "orders binary")
	scenario := flag.String("scenario", "crashes", "crashes or healthy")
	out := flag.String("out", "", "output file prefix")
	flag.Parse()
	rec := &recorder{}
	var pods []*pod
	switch *scenario {
	case "crashes":
		a := start(rec, *bin, "orders-7d4b9c-2xkqp", 18101)
		b := start(rec, *bin, "orders-7d4b9c-h8zvn", 18102)
		c := start(rec, *bin, "orders-7d4b9c-m5tqr", 18103)
		pods = []*pod{a, b, c}
		var wg sync.WaitGroup
		for _, p := range pods {
			wg.Add(1)
			go func(p *pod) { defer wg.Done(); p.traffic(30, true) }(p)
		}
		wg.Wait()
		a.post("/import", "1101,gadget,3,4.5\n1102,gadget\n")
		a.waitExit()
		b.hammer()
		b.waitExit()
		c.traffic(10, false)
		c.stop()
	case "healthy":
		a := start(rec, *bin, "orders-5f6d8b-q2wln", 18104)
		b := start(rec, *bin, "orders-5f6d8b-zt7kd", 18105)
		pods = []*pod{a, b}
		var wg sync.WaitGroup
		for _, p := range pods {
			wg.Add(1)
			go func(p *pod) { defer wg.Done(); p.traffic(30, false) }(p)
		}
		wg.Wait()
		a.post("/import", "1101,gadget,3,4.5\n1102,gizmo,1,9.99\n")
		time.Sleep(100 * time.Millisecond)
		a.stop()
		b.stop()
	default:
		log.Fatalf("unknown scenario %q", *scenario)
	}
	for _, p := range pods {
		p.stop()
	}
	sort.SliceStable(rec.lines, func(i, j int) bool { return rec.lines[i].when.Before(rec.lines[j].when) })
	write(*out+".log", func(w io.Writer) {
		// kubectl logs -l app=orders --prefix --timestamps
		for _, l := range rec.lines {
			fmt.Fprintf(w, "[pod/%s/orders] %s %s\n", l.pod, l.when.Format(time.RFC3339Nano), l.text)
		}
	})
	if *scenario != "crashes" {
		return
	}
	first := pods[0].name
	write(*out+"-cri.log", func(w io.Writer) {
		// /var/log/pods/.../orders/0.log on a containerd node
		for _, l := range rec.lines {
			if l.pod == first {
				fmt.Fprintf(w, "%s %s F %s\n", l.when.Format(time.RFC3339Nano), l.stream, l.text)
			}
		}
	})
	write(*out+"-docker.log", func(w io.Writer) {
		// /var/lib/docker/containers/<id>/<id>-json.log
		for _, l := range rec.lines {
			if l.pod == first {
				b, _ := json.Marshal(map[string]string{"log": l.text + "\n", "stream": l.stream, "time": l.when.Format(time.RFC3339Nano)})
				fmt.Fprintf(w, "%s\n", b)
			}
		}
	})
	write(*out+"-plain.log", func(w io.Writer) {
		// What the first pod printed, as a terminal would show it.
		for _, l := range rec.lines {
			if l.pod == first {
				fmt.Fprintln(w, l.text)
			}
		}
	})
}

func write(name string, f func(io.Writer)) {
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		log.Fatal(err)
	}
	fh, err := os.Create(name)
	if err != nil {
		log.Fatal(err)
	}
	f(fh)
	if err := fh.Close(); err != nil {
		log.Fatal(err)
	}
}
