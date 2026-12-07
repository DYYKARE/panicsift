# panicsift plugin

This plugin adds the `triaging-go-panics-in-logs` skill to Claude Code. When you share logs from a Go service or a CI run, Claude runs the bundled `scripts/run.sh`, which builds the tool from the Go files next to it. It finds panics, fatal errors, panics recovered by net/http and crash exits, groups repeats, and shows the code location, pods and time range for each. Claude then reads the code at each location and explains the cause. It needs Go 1.22 or newer. See the repository README for examples and limits.

Install it with:

    /plugin install panicsift --marketplace GillMacedo/panicsift
