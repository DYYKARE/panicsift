# Example programs

Made-up programs with bugs left in on purpose, so their logs hold real crashes.

- `cmd/orders`: a small order API. v1 dereferences a nil order for unknown IDs (recovered by net/http), panics in a worker goroutine on a short import line, and writes a map from every request with no lock (concurrent map writes under load). v2 (`-tags v2`) fixes the nil order, slices past the end for a high `page`, and sends http.Server's error log through slog JSON.
- `cmd/drive`: runs `orders` as three "pods", sends traffic, and writes the logs in `../logs`.
- `cmd/crashkinds`: crashes in a chosen way: nil, repanic, deadlock, stack overflow, or waits for SIGQUIT.
- `cmd/configcheck`: exits with `log.Fatal` when a setting is missing.
- `pricing`, `slowtest`: tests that panic or time out with `-tags crashdemo`.
- `broken`: doesn't compile with `-tags broken`.

Run `make logs` from the repository root to rebuild the logs.
