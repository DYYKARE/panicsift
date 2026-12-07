Add support for this log format: $ARGUMENTS

1. Get real output in that format. Prefer a real export from the tool that writes it. If you have to wrap real program output in the format yourself, say so in `examples/logs/README.md`.
2. Add the unwrapping to `decodeLine` or `decodeJSON` in `plugin/scripts/decode.go`. Keep the order of checks documented there.
3. Add tests in `plugin/scripts/panicsift_test.go`: the crashes in the new format are found with the same groups as the plain log, a healthy log in that format stays quiet, and the log cut in half exits 3.
4. Add the format to the README's list and to `CHANGELOG.md`, then run `make test`.
