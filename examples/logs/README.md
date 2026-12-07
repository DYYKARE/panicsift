# Example logs

Every line of program text here is real output from the programs in `examples/programs`, made with `make logs` on Linux arm64. Go 1.27.4 unless the folder says `go1.22` (Go 1.22.12).

| File | How it was made |
|---|---|
| `orders-v1.log` | `cmd/drive` ran three copies of `orders` v1 and sent them traffic with bad requests. Lines are wrapped the way `kubectl logs -l app=orders --prefix --timestamps` prints them |
| `orders-v1-cri.log` | The first pod's lines in the CRI container log file format (`TIME STREAM F TEXT`) |
| `orders-v1-docker.log` | The first pod's lines in Docker's `json-file` format |
| `orders-v1-plain.log` | The first pod's lines with no wrapper |
| `orders-v2.log` | The same traffic against `orders` v2 (`-tags v2`), which logs through slog JSON |
| `healthy.log` | Two pods of v2 with only good requests |
| `go1.22/orders-v1.log` | `orders-v1.log` again with the program built by Go 1.22.12 |
| `configcheck.log` | `go run ./cmd/configcheck`, which stops with `log.Fatal` |
| `test-panic.log`, `test-panic.json` | `go test -tags crashdemo ./pricing/`, plain and `-json` |
| `test-pass.log` | `go test -v ./pricing/` |
| `build-failed.log` | `go build -tags broken ./broken/` |
| `kinds/*.log`, `go1.22/*.log` | `cmd/crashkinds` crashing each way, and a test run past `-timeout` |

**What isn't real:** no cluster was used. `cmd/drive` adds the pod names, the kubectl prefix and timestamp, and the CRI and Docker wrappers, following those formats, with the time each line was read. Real kubectl, containerd and Docker output hasn't been tested. A client can retry a request after a panic resets the connection, so the logs hold more panics than bad requests.
