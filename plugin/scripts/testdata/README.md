# Test data

Real output, captured on Go 1.27 while trying to make panicsift report a clean result for a failed run: a `go test` run with a failing test (plain and `-json`), a test binary killed with SIGKILL, a `go test` build failure on stderr only, a `go run` with a missing module, and a `-race` program. `ansi.log` is the example `kinds/nil.log` with each line wrapped in ANSI color codes, after six logfmt lines.
