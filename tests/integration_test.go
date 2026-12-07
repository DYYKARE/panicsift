// Package tests builds panicsift and the example programs, crashes the
// programs for real, and checks what panicsift says about their output.
package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var bin, programs string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "panicsift-it")
	if err != nil {
		panic(err)
	}
	bin = dir
	programs, _ = filepath.Abs("../examples/programs")
	build := func(wd, out string, args ...string) {
		cmd := exec.Command("go", append([]string{"build", "-trimpath", "-o", filepath.Join(dir, out)}, args...)...)
		cmd.Dir = wd
		if b, err := cmd.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "build %s: %v\n%s", out, err, b)
			os.Exit(1)
		}
	}
	build("..", "panicsift", "./plugin/scripts")
	build(programs, "orders-v1", "./cmd/orders")
	build(programs, "orders-v2", "-tags", "v2", "./cmd/orders")
	build(programs, "crashkinds", "./cmd/crashkinds")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type result struct {
	Trusted bool
	New     int
	Groups  []struct {
		Kind    string
		Count   int
		Message string
		At      *struct{ Func string }
		Status  string
	}
}

func sift(t *testing.T, log []byte, args ...string) (result, int) {
	t.Helper()
	cmd := exec.Command(filepath.Join(bin, "panicsift"), append([]string{"-json"}, args...)...)
	cmd.Stdin = bytes.NewReader(log)
	out, _ := cmd.Output()
	var r result
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatalf("bad output %v: %s", err, out)
	}
	return r, cmd.ProcessState.ExitCode()
}

func freePort(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

// serve runs an orders binary, sends it requests, stops it and returns
// everything it printed on stdout and stderr.
func serve(t *testing.T, name string, paths []string) []byte {
	t.Helper()
	addr := freePort(t)
	var out bytes.Buffer
	cmd := exec.Command(filepath.Join(bin, name), "-addr", addr)
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
	}()
	up := false
	for i := 0; i < 200 && !up; i++ {
		if resp, err := http.Get("http://" + addr + "/healthz"); err == nil {
			resp.Body.Close()
			up = true
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if !up {
		t.Fatalf("%s didn't start: %s", name, out.String())
	}
	for _, p := range paths {
		if resp, err := http.Get("http://" + addr + p); err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}
	time.Sleep(100 * time.Millisecond)
	cmd.Process.Kill()
	cmd.Wait()
	return out.Bytes()
}

func TestFreshRecoveredPanics(t *testing.T) {
	log := serve(t, "orders-v1", []string{"/orders/1001", "/orders/9999", "/orders/1002", "/orders/8888"})
	r, code := sift(t, log, "-fail")
	if code != 1 || !r.Trusted || len(r.Groups) != 1 {
		t.Fatalf("exit %d: %+v\n%s", code, r, log)
	}
	g := r.Groups[0]
	if g.Kind != "recovered by net/http" || g.Count < 2 || g.At == nil || g.At.Func != "main.(*server).total" {
		t.Fatalf("%+v", g)
	}
}

func TestFreshSlogPanicsAndCompare(t *testing.T) {
	v1 := serve(t, "orders-v1", []string{"/orders/9999", "/orders?page=7"})
	v2 := serve(t, "orders-v2", []string{"/orders/9999", "/orders?page=7"})
	dir := t.TempDir()
	base := filepath.Join(dir, "v1.log")
	if err := os.WriteFile(base, v1, 0o644); err != nil {
		t.Fatal(err)
	}
	r, code := sift(t, v2, "-fail", "-base", base)
	if code != 1 || r.New != 1 || len(r.Groups) != 1 || !strings.Contains(r.Groups[0].Message, "slice bounds out of range") {
		t.Fatalf("exit %d %+v\nv2 log:\n%s", code, r, v2)
	}
}

func TestFreshHealthyRun(t *testing.T) {
	log := serve(t, "orders-v2", []string{"/orders/1001", "/orders/1002", "/orders?page=1", "/orders/4242"})
	r, code := sift(t, log, "-fail")
	if code != 0 || !r.Trusted || len(r.Groups) != 0 {
		t.Fatalf("exit %d %+v\n%s", code, r, log)
	}
}

func TestFreshCrashKinds(t *testing.T) {
	for kind, want := range map[string]string{
		"nil":           "invalid memory address or nil pointer dereference",
		"repanic":       "cleanup failed after: first failure",
		"deadlock":      "all goroutines are asleep - deadlock!",
		"stackoverflow": "stack overflow",
	} {
		out, _ := exec.Command(filepath.Join(bin, "crashkinds"), kind).CombinedOutput()
		r, code := sift(t, out, "-fail", "-text")
		if code != 1 || len(r.Groups) != 1 || !strings.Contains(r.Groups[0].Message, want) {
			t.Errorf("%s: exit %d %+v\n%s", kind, code, r, out)
		}
	}
}

// A build that fails must never come back clean.
func TestFreshFailedBuild(t *testing.T) {
	cmd := exec.Command("go", "build", "-tags", "broken", "-o", os.DevNull, "./broken/")
	cmd.Dir = programs
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("the broken package built")
	}
	for _, args := range [][]string{{}, {"-fail"}} {
		r, code := sift(t, out, args...)
		if code != 3 || r.Trusted {
			t.Errorf("%v: exit %d %+v\n%s", args, code, r, out)
		}
	}
}

// A go run of a program that exits through log.Fatal has no panic, and
// must still not be reported as clean.
func TestFreshLogFatal(t *testing.T) {
	cmd := exec.Command("go", "run", "./cmd/configcheck")
	cmd.Dir = programs
	cmd.Env = append(os.Environ(), "ORDERS_DATABASE_URL=")
	out, _ := cmd.CombinedOutput()
	r, code := sift(t, out, "-fail")
	if code != 1 || len(r.Groups) != 1 || r.Groups[0].Kind != "exit" || !strings.Contains(r.Groups[0].Message, "ORDERS_DATABASE_URL") {
		t.Fatalf("exit %d %+v\n%s", code, r, out)
	}
}
