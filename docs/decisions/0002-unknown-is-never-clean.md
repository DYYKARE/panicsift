# 0002: Unknown is never clean

**Decision:** input that can't be trusted gets exit code 3 and no verdict, with or without `-fail`, on either side of a comparison. This covers empty input, binary data, a file cut off mid-line or mid-stack, Docker JSON that doesn't parse, a split line with no last piece, compiler errors, a failed `go test` build, a failed `go` command, an error from the command that exported the logs, and text that doesn't look like a log.

**Why:** the tool's most important answer is "no crashes". A wrong "no crashes" sends people looking elsewhere during an incident. Two earlier tools from this account reported a failed build or an unreadable report as all clear, so every input kind is tested in its empty, garbage, cut-off and failed-command forms.

**Limits:** a log cut exactly at a line boundary, before any crash, looks complete and can't be detected. The README says so.

**Alternatives:** warnings with a normal result. Rejected, because people and agents read the first line and the exit code.
