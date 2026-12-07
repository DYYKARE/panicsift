# panicsift

Claude Code skill and Go CLI that finds Go panics, fatal errors and crash exits in service and CI logs and groups repeats.

## Architecture
`plugin/scripts/` holds the tool, standard library only, built by `run.sh` or `go run ./plugin/scripts`. `decode.go` unwraps each raw line (kubectl prefix and timestamps, CRI, Docker JSON, go test -json, journald, structured JSON). `parse.go` keeps a state machine per source, so interleaved pods don't mix, and records crashes and the problems that make an input untrustworthy. `group.go` builds group keys and compares two sets of logs. `main.go` has flags, exit codes and output. `plugin/skills/triaging-go-panics-in-logs/SKILL.md` tells Claude how to use it. See `docs/architecture.md`.

## Commands
- `make test`: gofmt, vet, unit tests and integration tests in `tests/`
- `make lint`: plugin and marketplace validation
- `make demo`: run on the example logs
- `make logs`: rebuild the example logs from `examples/programs` (needs Go 1.22.12 through GOTOOLCHAIN for the go1.22 logs)

## Conventions
- Standard library only. Never use the network, and never run anything from a log.
- Unknown is never clean: input that is empty, binary, cut off, a failed build or a failed export exits 3 with no verdict. Every new input format needs tests for these cases.
- Logs in `examples/logs/` are real program output. Say in `examples/logs/README.md` what was added around it, like the kubectl wrappers.
- Exit codes are part of the interface: 0, 1 with `-fail`, 2 usage, 3 untrusted.

## Do and don't
- Do say "not seen" for crashes missing from a later log, never "fixed".
- Don't say a service has no crashes because a log shows none.

## Definition of done
`make test` and `make lint` pass, and `ROADMAP.md`, `CHANGELOG.md` and docs are updated when relevant.
