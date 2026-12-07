package main

import (
	"bufio"
	"bytes"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Kinds of finding. The first group ends the process.
const (
	kindPanic     = "panic"
	kindFatal     = "fatal error"
	kindSignal    = "signal"
	kindTimeout   = "test timeout"
	kindHTTP      = "recovered by net/http"
	kindRecovered = "recovered panic"
	kindStack     = "stack trace"
	kindExit      = "exit"
	kindFatalLog  = "fatal log"
	kindTestFail  = "test failure"
)

func endsProcess(kind string) bool {
	switch kind {
	case kindHTTP, kindRecovered, kindStack:
		return false
	}
	return true
}

type Frame struct {
	Func string `json:"func"`
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
}

// Crash is one panic, fatal error, logged stack trace or exit in a log.
type Crash struct {
	Kind       string
	Messages   []string // the panic chain, or the single message
	Frames     []Frame  // frames of the goroutine that crashed
	Tests      []string // tests running when a test timed out
	Source     string
	Input      string
	Line       int // line of the header in the input
	When       time.Time
	Incomplete string // why the crash text is cut off, if it is
	ExitStatus int
}

// Input is what was read from one file.
type Input struct {
	Name     string
	Lines    int
	LogLines int // lines that look like log output
	Sources  map[string]bool
	First    time.Time
	Last     time.Time
	Problems []string
	Crashes  []*Crash
}

var (
	panicRe             = regexp.MustCompile(`^panic: (.*)$`)
	repanicRe           = regexp.MustCompile(`^\tpanic: (.*)$`)
	fatalRe             = regexp.MustCompile(`^fatal error: (.*)$`)
	signalRe            = regexp.MustCompile(`^(SIG[A-Z0-9]+): (.+)$`)
	httpPanicRe         = regexp.MustCompile(`http: panic serving (\S+): (.*)$`)
	goroutineRe         = regexp.MustCompile(`^goroutine \d+(?: gp=\S+ m=\S+(?: mp=\S+)?)? \[[^\]]*\]:$`)
	prefixedGoroutineRe = regexp.MustCompile(`goroutine \d+(?: gp=\S+ m=\S+(?: mp=\S+)?)? \[[^\]]*\]:`)
	funcRe              = regexp.MustCompile(`^(\S+)\(.*\)(?: fp=0x[0-9a-f]+ sp=0x[0-9a-f]+ pc=0x[0-9a-f]+)?$`)
	fileRe              = regexp.MustCompile(`^\t(.+):(\d+)(?: \+0x[0-9a-f]+)?(?: fp=0x[0-9a-f]+ sp=0x[0-9a-f]+ pc=0x[0-9a-f]+)?$`)
	createdRe           = regexp.MustCompile(`^created by (\S+)(?: in goroutine \d+)?$`)
	elidedRe            = regexp.MustCompile(`^\.\.\.(?:additional frames elided|\d+ frames elided)\.\.\.$`)
	registerRe          = regexp.MustCompile(`^[a-z][a-z0-9]{0,6}\s+0x[0-9a-f]+$`)
	runningTestRe       = regexp.MustCompile(`^\t\t(\S+) \(.*\)$`)
	exitStatusRe        = regexp.MustCompile(`^exit status (\d+)$`)
	testFailRe          = regexp.MustCompile(`^\s*--- FAIL: (\S+)`)
	klogFatalRe         = regexp.MustCompile(`^F\d{4} \d{2}:\d{2}:\d{2}\.\d+\s+\d+ \S+:\d+\] (.*)$`)
	logfmtFatalRe       = regexp.MustCompile(`(?:^|\s)level=(?:fatal|FATAL)(?:\s|$)`)
	ansiRe              = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	recoverLineRe       = regexp.MustCompile(`(?i)(?:panic(?:ked)?:? recovered|recovered (?:from )?(?:a )?panic|\[recovery\]|panic recover)`)
	logfmtMsgRe         = regexp.MustCompile(`(?:^|\s)msg=("(?:[^"\\]|\\.)*"|\S+)`)
)

// Patterns that show a line is log output, used to tell a log from garbage.
var logLikeRes = []*regexp.Regexp{
	regexp.MustCompile(`^\d{4}[-/]\d{2}[-/]\d{2}[T ]\d{2}:\d{2}`),
	regexp.MustCompile(`^[A-Z][a-z]{2} [ \d]\d \d{2}:\d{2}:\d{2} `),
	regexp.MustCompile(`^[IWEF]\d{4} \d{2}:\d{2}:\d{2}\.\d+`),
	regexp.MustCompile(`^\d{2}:\d{2}:\d{2}`),
	regexp.MustCompile(`(?:^|\s)(?:level|lvl|severity)=\w+`),
	regexp.MustCompile(`^\[?(?:TRACE|DEBUG|DBG|INFO|INF|WARN|WRN|WARNING|ERROR|ERR|FATAL|FTL)\b`),
	regexp.MustCompile(`^(?:=== (?:RUN|PAUSE|CONT|NAME)|\s*--- (?:PASS|FAIL|SKIP):|PASS$|FAIL$|ok  \t|FAIL\t|\?   \t)`),
	regexp.MustCompile(`^exit status \d+$`),
}

// Lines that mean the log export or the build failed, so the input isn't
// the program's log at all.
var exportErrorRes = []*regexp.Regexp{
	regexp.MustCompile(`^Error from server`),
	regexp.MustCompile(`^error: (?:container \S+ is not valid|a container name must be specified|previous terminated container|You must be logged in|the server doesn't have a resource type|unable to|error from server|no kind is registered|pods? "[^"]*" not found)`),
	regexp.MustCompile(`^Unable to connect to the server`),
	regexp.MustCompile(`^The connection to the server .* was refused`),
	regexp.MustCompile(`^No resources found`),
	regexp.MustCompile(`^Error response from daemon:`),
	regexp.MustCompile(`^Error: No such (?:container|object)`),
	regexp.MustCompile(`^-- No entries --$`),
	regexp.MustCompile(`^An error occurred \(\w+\) when calling`),
	regexp.MustCompile(`^ERROR: \(gcloud`),
	regexp.MustCompile(`^logcli: error`),
	regexp.MustCompile(`^no configuration file provided: not found$`),
	regexp.MustCompile(`^error: unexpected EOF$`),
	regexp.MustCompile(`(?i)^(?:unable to retrieve container logs|failed to try resolving symlinks|failed to load logs)`),
}

var (
	buildPkgRe   = regexp.MustCompile(`^# \S+(?: \[\S+\])?$`)
	goLoadErrRe  = regexp.MustCompile(`^(?:\S+\.go:\d+:\d+: (?:no required module provides package|package \S+ is not in std|missing go\.sum entry|cannot find package|could not import)|stat \S+: directory not found$|no Go files in |package \S+ is not in std|malformed import path|pattern \S+: )`)
	signalExitRe = regexp.MustCompile(`^signal: [a-z][a-z ]*$`)
	raceFoundRe  = regexp.MustCompile(`^Found \d+ data race\(s\)$`)
	pkgFailRe    = regexp.MustCompile(`^FAIL\t(\S+)\t`)
	pkgOKRe      = regexp.MustCompile(`^ok  \t`)
	compileErrRe = regexp.MustCompile(`^\S+\.go:\d+(?::\d+)?: `)
	testBuildRe  = regexp.MustCompile(`^FAIL\t\S+ \[(?:build failed|setup failed)\]$`)
	goCmdErrRe   = regexp.MustCompile(`^go: (?:cannot find main module|go\.mod file not found|updates to go\.mod needed|errors parsing go\.mod|module .* not found|.*no such file or directory|.*requires go >= |.*cannot find package|downloading .*: .*(?:error|failed))`)
)

const maxHeaderExtra = 20

// state of one source (a pod and stream, or a test package) while reading.
type source struct {
	name         string
	cur          *Crash
	phase        int // where we are in the current crash
	gor          int // goroutine headers seen in the current crash
	collect      bool
	header       []pending // lines held after a header, before the first goroutine
	partial      strings.Builder
	partialLine  int
	hasPartial   bool
	lastText     string
	lastFail     string
	lastWhen     time.Time
	runtimeLines []pending
	prevBuildPkg bool
	recovered    *Crash // a "recovered from panic" line, waiting to see if a stack follows
	crashed      bool   // a crash was seen since the last go test package result
	testReported bool   // a test failure was already reported for this package
}

type pending struct {
	text string
	line int
	when time.Time
}

const (
	phaseHeader = iota
	phaseStack
	phaseFile
	phaseRuntimeStack
)

type reader struct {
	// Go stack lines behind a line prefix this tool can't read.
	unknownPrefix     int
	unknownPrefixLine string
	in                *Input
	sources           map[string]*source
	order             []string
}

// readInput reads one log. It never fails: problems that make the input
// untrustworthy are recorded in Input.Problems.
func readInput(name string, r io.Reader) *Input {
	in := &Input{Name: name, Sources: map[string]bool{}}
	rd := &reader{in: in, sources: map[string]*source{}}
	br := bufio.NewReaderSize(r, 64*1024)
	var (
		nul, badUTF8, nonBlank, brokenJSON int
		lastHadNewline                     = true
		exportErr                          string
		sawBytes                           bool
	)
	const maxLine = 16 << 20
	for {
		raw, err := readLine(br, maxLine)
		if len(raw) > 0 {
			sawBytes = true
			in.Lines++
			lastHadNewline = raw[len(raw)-1] == '\n'
			b := bytes.TrimRight(raw, "\r\n")
			if bytes.IndexByte(b, 0) >= 0 {
				nul++
			}
			if !utf8.Valid(b) {
				badUTF8++
			}
			line := string(b)
			if strings.TrimSpace(line) != "" {
				nonBlank++
			}
			l := decodeLine(line)
			if l.brokenJSON {
				brokenJSON++
			}
			if l.wrapped {
				in.LogLines++
			} else if isLogLike(l.text) {
				in.LogLines++
			}
			if exportErr == "" {
				for _, re := range exportErrorRes {
					if (!l.wrapped && re.MatchString(line)) || re.MatchString(strings.TrimSpace(l.text)) {
						exportErr = line
						break
					}
				}
			}
			rd.feed(l, in.Lines)
		}
		if err == errLineTooLong {
			in.Problems = append(in.Problems, "line "+strconv.Itoa(in.Lines)+" is longer than 16 MiB, so the input isn't a log this tool can read")
			break
		}
		if err != nil {
			if err != io.EOF {
				in.Problems = append(in.Problems, "read error: "+err.Error())
			}
			break
		}
	}
	rd.finish()

	if !sawBytes || nonBlank == 0 {
		in.Problems = append(in.Problems, "the input is empty")
		return in
	}
	if nul > 0 || badUTF8*10 > in.Lines {
		in.Problems = append(in.Problems, "the input is binary or not UTF-8 text, so it isn't a log")
	}
	if !lastHadNewline {
		in.Problems = append(in.Problems, "the last line has no newline, so the input may be cut off")
	}
	if brokenJSON > 0 {
		in.Problems = append(in.Problems, strconv.Itoa(brokenJSON)+" Docker JSON log line(s) couldn't be read, so the input may be cut off or damaged")
	}
	if exportErr != "" {
		in.Problems = append(in.Problems, "the command that exported the log failed: "+clip(exportErr, 160))
	}
	for _, s := range rd.order {
		src := rd.sources[s]
		if src.hasPartial {
			in.Problems = append(in.Problems, "a split log line from "+displaySource(s)+" never got its last piece, so the input is cut off")
		}
	}
	return in
}

var errLineTooLong = io.ErrShortBuffer

func readLine(br *bufio.Reader, max int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := br.ReadSlice('\n')
		buf = append(buf, chunk...)
		if len(buf) > max {
			return buf[:max], errLineTooLong
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		return buf, err
	}
}

func isLogLike(s string) bool {
	for _, re := range logLikeRes {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

func (rd *reader) src(name string) *source {
	s := rd.sources[name]
	if s == nil {
		s = &source{name: name}
		rd.sources[name] = s
		rd.order = append(rd.order, name)
	}
	return s
}

func (rd *reader) feed(l logLine, lineNo int) {
	s := rd.src(l.source)
	if l.source != "" {
		rd.in.Sources[l.source] = true
	}
	if !l.when.IsZero() {
		s.lastWhen = l.when
		if rd.in.First.IsZero() || l.when.Before(rd.in.First) {
			rd.in.First = l.when
		}
		if l.when.After(rd.in.Last) {
			rd.in.Last = l.when
		}
	}
	if l.partial {
		if !s.hasPartial {
			s.partialLine = lineNo
		}
		s.partial.WriteString(l.text)
		s.hasPartial = true
		return
	}
	text := l.text
	if s.hasPartial {
		s.partial.WriteString(text)
		text = s.partial.String()
		s.partial.Reset()
		s.hasPartial = false
		lineNo = s.partialLine
	}
	if l.fatal != "" {
		rd.closeCrash(s)
		rd.add(&Crash{Kind: kindFatalLog, Messages: []string{l.fatal}, Source: l.source, Line: lineNo, When: l.when})
	}
	for _, t := range strings.Split(text, "\n") {
		rd.line(s, strings.TrimSuffix(t, "\r"), lineNo, l.when)
	}
}

func (rd *reader) add(c *Crash) {
	c.Input = rd.in.Name
	rd.in.Crashes = append(rd.in.Crashes, c)
}

func (rd *reader) start(s *source, c *Crash, lineNo int, when time.Time) {
	rd.closeCrash(s)
	c.Source = s.name
	c.Line = lineNo
	if when.IsZero() {
		when = s.lastWhen
	}
	c.When = when
	s.crashed = true
	s.cur = c
	s.phase = phaseHeader
	s.gor = 0
	s.collect = false
	s.header = nil
}

// closeCrash ends the current crash, marking it cut off when its stack is
// missing or ends in the middle of a frame.
func (rd *reader) closeCrash(s *source) {
	c := s.cur
	if c == nil {
		return
	}
	switch {
	case s.gor == 0:
		c.Incomplete = "no stack trace after the " + c.Kind + " line (cut off, or the program ran with GOTRACEBACK=none)"
	case s.phase == phaseFile:
		c.Incomplete = "the stack trace stops in the middle of a frame"
	case len(c.Frames) == 0 && c.Kind != kindSignal:
		c.Incomplete = "the stack trace has no frames"
	}
	rd.add(c)
	s.cur = nil
	s.header = nil
}

// line handles one line of program text from one source.
func (rd *reader) line(s *source, t string, lineNo int, when time.Time) {
	if strings.IndexByte(t, 0x1b) >= 0 {
		t = ansiRe.ReplaceAllString(t, "")
	}
	t = strings.TrimRight(t, " \r")
	if s.cur != nil {
		if rd.crashLine(s, t, lineNo) {
			return
		}
		// The line isn't part of the crash. Lines held after the header
		// weren't either, so give them back.
		held := s.header
		rd.closeCrash(s)
		for _, h := range held {
			rd.idle(s, h.text, h.line, h.when)
		}
	}
	rd.idle(s, t, lineNo, when)
}

// crashLine reports whether t continues the current crash.
func (rd *reader) crashLine(s *source, t string, lineNo int) bool {
	c := s.cur
	if s.phase == phaseFile {
		if m := fileRe.FindStringSubmatch(t); m != nil {
			if s.collect && len(c.Frames) > 0 {
				f := &c.Frames[len(c.Frames)-1]
				if f.File == "" {
					f.File = m[1]
					f.Line, _ = strconv.Atoi(m[2])
				}
			}
			s.phase = phaseStack
			return true
		}
		return false
	}
	if strings.TrimSpace(t) == "" {
		if s.phase == phaseHeader {
			s.header = append(s.header, pending{text: t, line: lineNo})
		}
		return true
	}
	if goroutineRe.MatchString(t) {
		if s.gor == 0 {
			for _, h := range s.header {
				if strings.TrimSpace(h.text) != "" && len(c.Messages) > 0 {
					c.Messages[len(c.Messages)-1] += "\n" + h.text
				}
			}
			s.header = nil
			s.collect = true
		} else {
			s.collect = false
		}
		s.gor++
		s.phase = phaseStack
		return true
	}
	if t == "runtime stack:" {
		s.phase = phaseRuntimeStack
		s.collect = false
		return true
	}
	if s.phase == phaseStack || s.phase == phaseRuntimeStack {
		if m := createdRe.FindStringSubmatch(t); m != nil {
			s.collect = false
			s.phase = phaseFile
			return true
		}
		if m := funcRe.FindStringSubmatch(t); m != nil {
			if s.collect {
				c.Frames = append(c.Frames, Frame{Func: m[1]})
			}
			s.phase = phaseFile
			return true
		}
		if elidedRe.MatchString(t) || registerRe.MatchString(t) || t == "\tgoroutine running on other thread; stack unavailable" {
			return true
		}
		if m := exitStatusRe.FindStringSubmatch(t); m != nil {
			c.ExitStatus, _ = strconv.Atoi(m[1])
			rd.closeCrash(s)
			return true
		}
		if strings.HasPrefix(t, "PC=0x") || strings.HasPrefix(t, "[signal ") {
			return true
		}
		return false
	}
	// Header phase: lines between the header and the first goroutine.
	switch {
	case repanicRe.MatchString(t):
		c.Messages = append(c.Messages, cleanPanicMessage(repanicRe.FindStringSubmatch(t)[1]))
		return true
	case strings.HasPrefix(t, "[signal ") || strings.HasPrefix(t, "PC=0x") || t == "\trunning tests:" || strings.HasPrefix(t, "runtime: ") || strings.HasPrefix(t, "[originating from goroutine"):
		return true
	case runningTestRe.MatchString(t):
		c.Tests = append(c.Tests, runningTestRe.FindStringSubmatch(t)[1])
		return true
	case fatalRe.MatchString(t) && c.Kind == kindSignal:
		return true
	}
	if exitStatusRe.MatchString(t) {
		return false
	}
	if len(s.header) < maxHeaderExtra {
		s.header = append(s.header, pending{text: t, line: lineNo})
		return true
	}
	return false
}

// idle handles a line outside any crash.
func (rd *reader) idle(s *source, t string, lineNo int, when time.Time) {
	if strings.TrimSpace(t) == "" {
		return
	}
	if strings.HasPrefix(t, "runtime: ") {
		s.runtimeLines = append(s.runtimeLines, pending{text: t, line: lineNo, when: when})
		if len(s.runtimeLines) > 5 {
			s.runtimeLines = s.runtimeLines[1:]
		}
		return
	}
	if s.recovered != nil && !goroutineRe.MatchString(t) {
		rd.add(s.recovered)
		s.recovered = nil
	}
	s.recovered = nil
	held := s.runtimeLines
	s.runtimeLines = nil
	if m := fatalRe.FindStringSubmatch(t); m != nil {
		start := lineNo
		if len(held) > 0 {
			start = held[0].line
		}
		rd.start(s, &Crash{Kind: kindFatal, Messages: []string{m[1]}}, start, when)
		return
	}
	for _, h := range held {
		s.lastText = h.text
	}
	if m := panicRe.FindStringSubmatch(t); m != nil {
		kind := kindPanic
		if strings.HasPrefix(m[1], "test timed out after ") {
			kind = kindTimeout
		}
		rd.start(s, &Crash{Kind: kind, Messages: []string{cleanPanicMessage(m[1])}}, lineNo, when)
		return
	}
	if m := httpPanicRe.FindStringSubmatch(t); m != nil {
		rd.start(s, &Crash{Kind: kindHTTP, Messages: []string{m[2]}}, lineNo, when)
		return
	}
	if m := signalRe.FindStringSubmatch(t); m != nil {
		rd.start(s, &Crash{Kind: kindSignal, Messages: []string{m[1] + ": " + m[2]}}, lineNo, when)
		return
	}
	if goroutineRe.MatchString(t) {
		kind, msg := kindStack, "(no panic message before the stack)"
		if strings.Contains(strings.ToLower(s.lastText), "panic") {
			kind, msg = kindRecovered, stripLogPrefix(s.lastText)
		}
		rd.start(s, &Crash{Kind: kind, Messages: []string{msg}}, lineNo, when)
		s.gor = 1
		s.collect = true
		s.phase = phaseStack
		return
	}
	if m := exitStatusRe.FindStringSubmatch(t); m != nil {
		code, _ := strconv.Atoi(m[1])
		if code != 0 {
			c := &Crash{Kind: kindExit, ExitStatus: code, Messages: []string{stripLogPrefix(s.lastText)}}
			if s.lastFail != "" {
				c.Kind = kindTestFail
				c.Messages = []string{"--- FAIL: " + s.lastFail}
				s.testReported = true
			}
			if c.Messages[0] == "" {
				c.Messages[0] = "(no output before it)"
			}
			c.Source, c.Line, c.When = s.name, lineNo, orWhen(when, s.lastWhen)
			if !(c.Kind == kindTestFail && s.crashed) {
				rd.add(c)
			}
		}
		return
	}
	if m := pkgFailRe.FindStringSubmatch(t); m != nil && !testBuildRe.MatchString(t) {
		// Newer go test prints no exit status line, only FAIL lines.
		if !s.testReported && !s.crashed {
			msg := "FAIL " + m[1]
			if s.lastFail != "" {
				msg = "--- FAIL: " + s.lastFail
			}
			rd.add(&Crash{Kind: kindTestFail, Messages: []string{msg}, Source: s.name, Line: lineNo, When: orWhen(when, s.lastWhen)})
		}
		s.lastFail, s.testReported, s.crashed = "", false, false
	}
	if pkgOKRe.MatchString(t) {
		s.lastFail, s.testReported, s.crashed = "", false, false
	}
	if signalExitRe.MatchString(t) || raceFoundRe.MatchString(t) {
		rd.add(&Crash{Kind: kindExit, Messages: []string{t}, Source: s.name, Line: lineNo, When: orWhen(when, s.lastWhen)})
	}
	if m := testFailRe.FindStringSubmatch(t); m != nil {
		if s.lastFail == "" {
			s.lastFail = m[1]
		}
	}
	if recoverLineRe.MatchString(t) && !strings.Contains(t, "http: panic serving") {
		s.recovered = &Crash{Kind: kindRecovered, Messages: []string{stripLogPrefix(t)}, Source: s.name, Line: lineNo, When: orWhen(when, s.lastWhen)}
	}
	if m := klogFatalRe.FindStringSubmatch(t); m != nil {
		rd.add(&Crash{Kind: kindFatalLog, Messages: []string{m[1]}, Source: s.name, Line: lineNo, When: orWhen(when, s.lastWhen)})
	} else if logfmtFatalRe.MatchString(t) {
		msg := t
		if m := logfmtMsgRe.FindStringSubmatch(t); m != nil {
			msg = m[1]
			if u, err := strconv.Unquote(msg); err == nil {
				msg = u
			}
		}
		rd.add(&Crash{Kind: kindFatalLog, Messages: []string{msg}, Source: s.name, Line: lineNo, When: orWhen(when, s.lastWhen)})
	}
	if prefixedGoroutineRe.MatchString(t) {
		rd.unknownPrefix++
		if rd.unknownPrefixLine == "" {
			rd.unknownPrefixLine = t
		}
	}
	rd.trustLine(s, t)
	if !strings.HasPrefix(t, "FAIL") && t != "PASS" {
		s.lastText = t
	}
}

// trustLine records lines that show the program was never built.
func (rd *reader) trustLine(s *source, t string) {
	add := func(p string) {
		for _, q := range rd.in.Problems {
			if q == p {
				return
			}
		}
		rd.in.Problems = append(rd.in.Problems, p)
	}
	afterHeader := s.prevBuildPkg
	if afterHeader && compileErrRe.MatchString(t) {
		add("the log holds compiler errors, so the program was never built or run: " + clip(t, 160))
	}
	s.prevBuildPkg = buildPkgRe.MatchString(t)
	if testBuildRe.MatchString(t) {
		add("go test couldn't build a package, so its tests never ran: " + t)
	}
	if !afterHeader && compileErrRe.MatchString(t) && strings.Count(strings.SplitN(t, " ", 2)[0], ":") == 3 {
		// file.go:LINE:COL: is how the compiler and go vet report errors.
		add("the log holds Go compiler or vet errors, so the program may never have run: " + clip(t, 160))
	}
	if goLoadErrRe.MatchString(t) {
		add("the go command couldn't load the program, so it never ran: " + clip(t, 160))
	}
	if goCmdErrRe.MatchString(t) {
		add("the go command failed, so the program never ran: " + clip(t, 160))
	}
}

func (rd *reader) finish() {
	for _, name := range rd.order {
		s := rd.sources[name]
		if s.cur != nil {
			held := s.header
			gor := s.gor
			rd.closeCrash(s)
			if gor == 0 {
				for _, h := range held {
					rd.idle(s, h.text, h.line, h.when)
				}
			}
		}
		for _, h := range s.runtimeLines {
			s.lastText = h.text
		}
		if s.recovered != nil {
			rd.add(s.recovered)
			s.recovered = nil
		}
	}
	if rd.unknownPrefix > 0 {
		rd.in.Problems = append(rd.in.Problems, strconv.Itoa(rd.unknownPrefix)+" line(s) look like Go stack traces behind a prefix panicsift can't read, so crashes may be missed: "+clip(rd.unknownPrefixLine, 120))
	}
	for _, c := range rd.in.Crashes {
		if c.Incomplete != "" {
			rd.in.Problems = append(rd.in.Problems, "a "+c.Kind+" at line "+strconv.Itoa(c.Line)+" is cut off: "+c.Incomplete)
		}
	}
}

func orWhen(a, b time.Time) time.Time {
	if a.IsZero() {
		return b
	}
	return a
}

func cleanPanicMessage(s string) string {
	for _, suf := range []string{" [recovered, repanicked]", " [recovered]"} {
		s = strings.TrimSuffix(s, suf)
	}
	return s
}

var logPrefixRes = []*regexp.Regexp{
	regexp.MustCompile(`^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}(?:\.\d+)? (?:\S+\.go:\d+: )?`),
	regexp.MustCompile(`^\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})? `),
}

func stripLogPrefix(s string) string {
	for _, re := range logPrefixRes {
		s = re.ReplaceAllString(s, "")
	}
	return strings.TrimSpace(s)
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func displaySource(s string) string {
	if s == "" {
		return "the log"
	}
	return s
}
