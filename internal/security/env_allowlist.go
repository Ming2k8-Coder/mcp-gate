package security

import "strings"

// DefaultSubprocessEnvAllowlist enumerates safe environment variables passed to
// subprocesses when strict allowlist mode is enabled.
var DefaultSubprocessEnvAllowlist = []string{
	"PATH",
	"HOME",
	"USER",
	"LOGNAME",
	"SHELL",
	"TERM",
	"LANG",
	"LC_ALL",
	"LC_CTYPE",
	"TMPDIR",
	"TEMP",
	"TMP",
	"XDG_CONFIG_HOME",
	"XDG_CACHE_HOME",
	"XDG_DATA_HOME",
	"GOPATH",
	"GOROOT",
	"GOMODCACHE",
	"GOCACHE",
	"CARGO_HOME",
	"RUSTUP_HOME",
	"BUN_INSTALL",
	"NODE_ENV",
	"CI",
	"NO_COLOR",
	"TZ",
}

// FilterEnvAllowlist returns only key=value entries from env whose key is in allowed.
// Comparison is case-sensitive on Unix conventions; passing extraKeys extends the set.
func FilterEnvAllowlist(env []string, extraKeys ...string) []string {
	allow := make(map[string]struct{}, len(DefaultSubprocessEnvAllowlist)+len(extraKeys))
	for _, k := range DefaultSubprocessEnvAllowlist {
		allow[k] = struct{}{}
	}
	for _, k := range extraKeys {
		if t := strings.TrimSpace(k); t != "" {
			allow[t] = struct{}{}
		}
	}
	out := make([]string, 0, len(allow))
	for _, kv := range env {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			continue
		}
		if _, ok := allow[kv[:idx]]; ok {
			out = append(out, kv)
		}
	}
	return out
}
