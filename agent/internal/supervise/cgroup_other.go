//go:build !linux

package supervise

import "log/slog"

// nestCgroup is a no-op off Linux, where there is no cgroup to nest in.
func nestCgroup([]string, *slog.Logger) string { return "" }
