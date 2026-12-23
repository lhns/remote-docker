package rewrite

import (
	"log/slog"
	"os"
	"strings"
	"time"
)

// Test-only knobs, undocumented: the integration suite shrinks the guard
// window and the collection interval so it need not wait out half an hour.
const (
	GuardWindowEnv  = "REMOTE_DOCKER_GUARD_WINDOW"
	CollectEveryEnv = "REMOTE_DOCKER_COLLECT_EVERY"
)

// CollectEvery is how often a hosting session collects unused share volumes.
const CollectEvery = time.Hour

// GuardWindowFromEnv is GuardWindowEnv as a duration, 0 (the default) when
// unset or not a positive duration.
func GuardWindowFromEnv(log *slog.Logger) time.Duration {
	return durationEnv(log, GuardWindowEnv, 0)
}

// CollectEveryFromEnv is CollectEveryEnv as a duration, CollectEvery by
// default.
func CollectEveryFromEnv(log *slog.Logger) time.Duration {
	return durationEnv(log, CollectEveryEnv, CollectEvery)
}

func durationEnv(log *slog.Logger, name string, def time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		if log != nil {
			log.Warn("ignoring " + name + "=" + v + ": not a positive duration")
		}
		return def
	}
	return d
}
