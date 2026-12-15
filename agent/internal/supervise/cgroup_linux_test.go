//go:build linux

package supervise

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeCgroup(t *testing.T) (root, dir string) {
	t.Helper()
	root = t.TempDir()
	dir = filepath.Join(root, "kubepods", "pod1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("cgroup.procs", "1\n7\nabc\n")
	write("cgroup.controllers", "cpu memory pids\n")
	return root, dir
}

func TestMoveIntoChild(t *testing.T) {
	root, dir := fakeCgroup(t)
	for range 2 { // the second run is an agent restarting in the same pod
		if err := moveIntoChild(root, "/kubepods/pod1"); err != nil {
			t.Fatal(err)
		}
	}
	procs, err := os.ReadFile(filepath.Join(dir, "agent", "cgroup.procs"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(string(procs)); strings.Join(got, ",") != "1,7,1,7" {
		t.Errorf("moved pids = %v", got)
	}
	sub, err := os.ReadFile(filepath.Join(dir, "cgroup.subtree_control"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sub), "+cpu +memory +pids") {
		t.Errorf("subtree_control = %q", sub)
	}
}

func TestMoveIntoChildMissingCgroup(t *testing.T) {
	if err := moveIntoChild(t.TempDir(), "/nope"); err == nil {
		t.Fatal("want an error for a cgroup with no cgroup.procs")
	}
}
