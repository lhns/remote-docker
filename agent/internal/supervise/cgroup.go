package supervise

import (
	"path"
	"strings"
)

// cgroupPlan decides whether and where the agent nests itself before dockerd
// starts, from the content of /proc/self/cgroup. See ADR 0035 (2026-12-14).
//
// own is the cgroup holding the workspace (the pod's, when the agent already
// sits in its own "agent" child), parent is what dockerd gets as
// --cgroup-parent, and skip is why nothing is to be done; own and parent are
// empty then.
func cgroupPlan(selfCgroup string, v2 bool, args []string) (own, parent, skip string) {
	if !v2 {
		return "", "", "cgroup v2 is not mounted; leaving cgroups alone"
	}
	var lines []string
	for _, l := range strings.Split(selfCgroup, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "0::/") {
		return "", "", "not a unified cgroup v2 hierarchy; leaving cgroups alone"
	}
	p := path.Clean(strings.TrimPrefix(lines[0], "0::"))
	if p == "/" {
		// A private cgroup namespace: dind's own wrapper nests at the root.
		return "", "", "private cgroup namespace; dind's wrapper handles it"
	}
	if a := dockerdCgroupArg(args); a != "" {
		return "", "", "dockerd args set " + a + "; leaving cgroups alone"
	}
	// An agent restarted in the same pod is already in its own child.
	own = p
	if path.Base(p) == agentCgroup {
		own = path.Dir(p)
	}
	if own == "/" {
		return "", "", "the agent's cgroup is the namespace root; dind's wrapper handles it"
	}
	return own, path.Join(own, "docker"), ""
}

const agentCgroup = "agent"

// dockerdCgroupArg names the user's own cgroup choice in the dockerd args,
// which this must not override: --cgroup-parent, or the systemd driver, which
// takes slice names rather than paths.
func dockerdCgroupArg(args []string) string {
	for i, a := range args {
		switch {
		case a == "--cgroup-parent" || strings.HasPrefix(a, "--cgroup-parent="):
			return "--cgroup-parent"
		case a == "--exec-opt" && i+1 < len(args) && args[i+1] == "native.cgroupdriver=systemd",
			a == "--exec-opt=native.cgroupdriver=systemd":
			return "native.cgroupdriver=systemd"
		}
	}
	return ""
}
