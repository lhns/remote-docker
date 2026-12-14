package supervise

import "testing"

func TestCgroupPlan(t *testing.T) {
	tests := []struct {
		name         string
		self         string
		v2           bool
		args         []string
		own, parent  string
		skipContains string
	}{
		{"host path", "0::/kubepods/burstable/pod1/abc\n", true, nil, "/kubepods/burstable/pod1/abc", "/kubepods/burstable/pod1/abc/docker", ""},
		{"restart in the same pod", "0::/kubepods/pod1/abc/agent\n", true, nil, "/kubepods/pod1/abc", "/kubepods/pod1/abc/docker", ""},
		{"private namespace", "0::/\n", true, nil, "", "", "private"},
		{"agent child of the root", "0::/agent\n", true, nil, "", "", "namespace root"},
		{"v1 lines", "12:memory:/a\n11:cpu:/a\n0::/a\n", true, nil, "", "", "not a unified"},
		{"v2 not mounted", "0::/a\n", false, nil, "", "", "v2"},
		{"empty", "", true, nil, "", "", "not a unified"},
		{"garbage", "hello", true, nil, "", "", "not a unified"},
		{"parent equals", "0::/a\n", true, []string{"--cgroup-parent=x"}, "", "", "--cgroup-parent"},
		{"parent spaced", "0::/a\n", true, []string{"--cgroup-parent", "x"}, "", "", "--cgroup-parent"},
		{"systemd spaced", "0::/a\n", true, []string{"--exec-opt", "native.cgroupdriver=systemd"}, "", "", "systemd"},
		{"systemd equals", "0::/a\n", true, []string{"--exec-opt=native.cgroupdriver=systemd"}, "", "", "systemd"},
		{"other args", "0::/a\n", true, []string{"--storage-driver=overlay2"}, "/a", "/a/docker", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			own, parent, skip := cgroupPlan(tc.self, tc.v2, tc.args)
			if own != tc.own || parent != tc.parent {
				t.Errorf("got own=%q parent=%q, want own=%q parent=%q", own, parent, tc.own, tc.parent)
			}
			if (skip == "") != (tc.skipContains == "") || !contains(skip, tc.skipContains) {
				t.Errorf("skip = %q, want it to contain %q", skip, tc.skipContains)
			}
		})
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestArgsCarryCgroupParent(t *testing.T) {
	d := &Dockerd{Args: []string{"--x"}, cgroupParent: "--cgroup-parent=/a/docker"}
	got := d.args()
	want := []string{"dockerd", "--host=unix:///var/run/docker.sock", "--cgroup-parent=/a/docker", "--x"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
