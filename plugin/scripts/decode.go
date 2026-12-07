package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A decoded line: the text a program wrote, where it came from, and when.
type logLine struct {
	source     string    // pod/container and stream, test package, or systemd unit
	when       time.Time // zero when the line has no timestamp
	text       string    // the program's own text, which may hold several lines
	partial    bool      // a CRI or Docker piece that continues on the next line
	wrapped    bool      // came from a known log format, so it is log output
	fatal      string    // message of a structured log line at fatal level
	brokenJSON bool      // looked like a Docker or CRI JSON record and didn't parse
}

var (
	kubectlPrefixRe = regexp.MustCompile(`^\[((?:pod|deployment|job|statefulset|daemonset|replicaset)/[^\]\s]+)\] `)
	rfc3339PrefixRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})) ?`)
	composePrefixRe = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9_.-]*)\s+\| `)
	criStreamRe     = regexp.MustCompile(`^(stdout|stderr) ([FP])(?: |$)`)
	stdLogDateRe    = regexp.MustCompile(`^(\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}(?:\.\d+)?) `)
)

// decodeLine unwraps one raw line of a log export. It understands, in this
// order, kubectl's --prefix, an RFC 3339 timestamp such as kubectl's
// --timestamps or the CRI log file format, the CRI stream and partial flag,
// and JSON records from Docker's json-file driver, go test -json, journalctl
// -o json, and structured loggers.
func decodeLine(raw string) logLine {
	var l logLine
	rest := raw
	if m := kubectlPrefixRe.FindStringSubmatch(rest); m != nil {
		l.source = m[1]
		l.wrapped = true
		rest = rest[len(m[0]):]
	}
	if l.source == "" {
		// docker compose logs: "api-1  | text".
		if m := composePrefixRe.FindStringSubmatch(rest); m != nil {
			l.source = m[1]
			l.wrapped = true
			rest = rest[len(m[0]):]
		}
	}
	if m := rfc3339PrefixRe.FindStringSubmatch(rest); m != nil {
		if t, err := time.Parse(time.RFC3339Nano, m[1]); err == nil {
			l.when = t
			l.wrapped = true
			rest = rest[len(m[0]):]
			if c := criStreamRe.FindStringSubmatch(rest); c != nil {
				l.source = joinSource(l.source, c[1])
				l.partial = c[2] == "P"
				rest = rest[len(c[0]):]
			}
		}
	}
	trimmed := strings.TrimSpace(rest)
	if strings.HasPrefix(trimmed, "{") {
		if decodeJSON(trimmed, &l) {
			return l
		}
		if strings.HasPrefix(trimmed, `{"log":`) {
			l.brokenJSON = true
			l.text = ""
			return l
		}
	}
	l.text = rest
	if l.when.IsZero() {
		if m := stdLogDateRe.FindStringSubmatch(rest); m != nil {
			if t, err := time.Parse("2006/01/02 15:04:05.999999999", m[1]); err == nil {
				l.when = t
			}
		}
	}
	return l
}

func joinSource(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + " " + b
}

// Keys that structured loggers use for the message and the stack.
var messageKeys = []string{"msg", "message", "error", "err", "stacktrace", "stack", "panic"}

func decodeJSON(s string, l *logLine) bool {
	var m map[string]any
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil || dec.More() {
		return false
	}
	l.wrapped = true
	str := func(k string) (string, bool) {
		v, ok := m[k].(string)
		return v, ok
	}
	if t := jsonTime(m); !t.IsZero() && l.when.IsZero() {
		l.when = t
	}
	// Docker json-file: {"log":"text\n","stream":"stderr","time":"..."}.
	// A line longer than 16 KiB is split, and only the last piece ends in \n.
	if v, ok := str("log"); ok {
		stream, _ := str("stream")
		l.source = joinSource(l.source, stream)
		if strings.HasSuffix(v, "\n") {
			v = strings.TrimSuffix(v, "\n")
		} else {
			l.partial = true
		}
		l.text = strings.TrimSuffix(v, "\r")
		return true
	}
	// go test -json: one event per line, output in "Output".
	if v, ok := str("Output"); ok {
		if _, has := m["Action"]; has {
			pkg, _ := str("Package")
			l.source = joinSource(l.source, pkg)
			l.text = strings.TrimSuffix(strings.TrimSuffix(v, "\n"), "\r")
			if !strings.HasSuffix(v, "\n") {
				l.partial = true
			}
			return true
		}
	}
	if _, has := m["Action"]; has {
		if _, has := m["Package"]; has {
			return true // a go test -json event with no output
		}
	}
	// journalctl -o json.
	if arr, ok := m["MESSAGE"].([]any); ok {
		// journalctl writes MESSAGE as a byte array when it holds control characters.
		b := make([]byte, 0, len(arr))
		for _, e := range arr {
			if n, ok := e.(json.Number); ok {
				if i, err := strconv.Atoi(string(n)); err == nil && i >= 0 && i < 256 {
					b = append(b, byte(i))
				}
			}
		}
		m["MESSAGE"] = string(b)
	}
	if v, ok := str("MESSAGE"); ok {
		unit, _ := str("_SYSTEMD_UNIT")
		if unit == "" {
			unit, _ = str("SYSLOG_IDENTIFIER")
		}
		l.source = joinSource(l.source, unit)
		l.text = v
		return true
	}
	// Google Cloud Logging exports.
	if v, ok := str("textPayload"); ok {
		l.text = v
		return true
	}
	// Structured application logs. Keep text only when a field holds Go
	// crash output, such as http.Server's ErrorLog sent through slog.
	for _, k := range messageKeys {
		if v, ok := str(k); ok && looksLikeCrashText(v) {
			l.text = v
			break
		}
	}
	if l.text == "" {
		l.text = findCrashText(m, 0)
	}
	if l.text == "" {
		// A recovery middleware's own log line, such as "recovered from panic".
		for _, k := range []string{"msg", "message"} {
			if v, ok := str(k); ok && recoverLineRe.MatchString(v) {
				l.text = v
				if p, ok := m["panic"]; ok {
					l.text += ": " + fmt.Sprint(p)
				}
				break
			}
		}
	}
	if lv, ok := str("level"); ok && isFatalLevel(lv) {
		msg, _ := str("msg")
		if msg == "" {
			msg, _ = str("message")
		}
		if msg == "" {
			msg = "(no message)"
		}
		l.fatal = msg
	}
	return true
}

// findCrashText looks through nested fields for Go crash output, for
// loggers that keep the stack under a key of their own.
func findCrashText(v any, depth int) string {
	if depth > 4 {
		return ""
	}
	switch x := v.(type) {
	case string:
		if looksLikeCrashText(x) {
			return x
		}
	case map[string]any:
		for _, e := range x {
			if s := findCrashText(e, depth+1); s != "" {
				return s
			}
		}
	case []any:
		for _, e := range x {
			if s := findCrashText(e, depth+1); s != "" {
				return s
			}
		}
	}
	return ""
}

func isFatalLevel(s string) bool {
	switch strings.ToLower(s) {
	case "fatal", "ftl", "critical", "crit", "emerg", "emergency":
		return true
	}
	return false
}

func looksLikeCrashText(s string) bool {
	if strings.Contains(s, "http: panic serving ") {
		return true
	}
	if !strings.Contains(s, "\n") {
		return false
	}
	return strings.HasPrefix(s, "panic: ") || strings.HasPrefix(s, "fatal error: ") || goroutineInTextRe.MatchString(s)
}

var goroutineInTextRe = regexp.MustCompile(`(?m)^goroutine \d+ .*\[[^\]]*\]:$`)

func jsonTime(m map[string]any) time.Time {
	for _, k := range []string{"time", "ts", "timestamp", "@timestamp", "Time"} {
		switch v := m[k].(type) {
		case string:
			if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
				return t
			}
		case json.Number:
			// zap's default: seconds since the epoch, as a float.
			if f, err := strconv.ParseFloat(string(v), 64); err == nil && f > 1e9 && f < 1e10 {
				sec := int64(f)
				return time.Unix(sec, int64((f-float64(sec))*1e9)).UTC()
			}
		}
	}
	if v, ok := m["__REALTIME_TIMESTAMP"].(string); ok {
		if us, err := strconv.ParseInt(v, 10, 64); err == nil {
			return time.UnixMicro(us).UTC()
		}
	}
	return time.Time{}
}
