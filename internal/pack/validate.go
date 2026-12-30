package pack

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Keep a portable subset of npm names, including optional scopes. Core modules
// would shadow bare imports of unscoped packages. Scoped names do not collide.
var packagePattern = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._-]*/)?[a-z0-9][a-z0-9._-]*$`)

func validPackageName(name string) bool {
	if len(name) > 214 || !packagePattern.MatchString(name) {
		return false
	}
	switch name {
	case "node_modules", "favicon.ico":
		return false
	case "assert", "async_hooks", "buffer", "child_process", "cluster", "console", "constants",
		"crypto", "dgram", "diagnostics_channel", "dns", "domain", "events", "fs", "http",
		"http2", "https", "inspector", "module", "net", "os", "path", "perf_hooks", "process",
		"punycode", "querystring", "readline", "repl", "stream", "string_decoder", "sys",
		"timers", "tls", "trace_events", "tty", "url", "util", "v8", "vm", "wasi", "worker_threads", "zlib":
		return false
	}
	return true
}

// npm strips build metadata when canonicalizing a version. Require identical
// canonical versions for the root, each platform package and its dependency.
var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

func validVersion(version string) bool {
	if len(version) > 256 || !versionPattern.MatchString(version) {
		return false
	}
	core, pre, _ := strings.Cut(version, "-")
	for n := range strings.SplitSeq(core, ".") {
		if _, err := strconv.ParseUint(n, 10, 53); err != nil {
			return false
		}
	}
	for id := range strings.SplitSeq(pre, ".") {
		if len(id) > 1 && id[0] == '0' && strings.Trim(id, "0123456789") == "" {
			return false
		}
	}
	return true
}

func (m Meta) Validate() error {
	if !validPackageName(m.Name) {
		return fmt.Errorf("invalid or reserved npm name; choose a lowercase package name with -name")
	}
	if !validVersion(m.Version) {
		return fmt.Errorf("invalid npm version; use major.minor.patch with optional prerelease and no build metadata")
	}
	return nil
}
