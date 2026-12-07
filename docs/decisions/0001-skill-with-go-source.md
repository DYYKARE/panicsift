# 0001: A skill with Go source, not an MCP server

**Decision:** ship a Claude Code skill that builds a standard-library Go program from source with `run.sh`, and the same program as a CLI with `go run`.

**Why:** the agent needs one command that reads a file and prints a summary. A skill with a script does that, and Go teams already have Go installed. An MCP server would add a package, a process and a protocol for no extra ability. The CLI also works in CI and in a terminal.

**Alternatives:** an MCP server, if agents need to stream logs from a cluster in the future. That would need cluster access, which this tool avoids on purpose.
