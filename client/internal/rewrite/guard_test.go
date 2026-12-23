package rewrite

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/lhns/remote-docker/core/workspace"
)

// clock is a hand-set time for the guard.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// ensure runs a create for dir through a rewriter sharing guard.
func ensure(t *testing.T, guard *Guard, dir string) {
	t.Helper()
	r := &Rewriter{Shares: &fakeSharer{}, Volumes: &blockingVolumes{}, NFSPort: 30000, Guard: guard}
	body := []byte(`{"HostConfig":{"Binds":["` + dir + `:/w"]}}`)
	if _, err := r.ContainerCreate(t.Context(), body); err != nil {
		t.Fatalf("ContainerCreate: %v", err)
	}
}

// The bug this guards against costs a container its filesystem and says
// nothing: the collector deletes a volume that exists but is not yet named by
// any container, and the daemon then RECREATES it as an empty local volume
// when the container starts. `remote-docker start && docker run -v $PWD:/w`
// failed in CI with the project directory mounted empty.
func TestCollectSparesAVolumeJustEnsured(t *testing.T) {
	name := workspace.VolumeNameForID("", defaultShareID("/home/alice/project"))
	clk := &clock{t: time.Now()}
	guard := &Guard{clock: clk.now}
	ensure(t, guard, "/home/alice/project")

	store := &fakeVolumeStore{volumes: []Volume{managed(name, "alice")}}
	c := newCollector(store, "alice")
	c.Guard = guard

	clk.t = clk.t.Add(GuardWindow - time.Minute)
	removed, err := c.Collect(t.Context())
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if removed != 0 || len(store.removed) != 0 {
		t.Errorf("removed %d %v inside the window, want nothing", removed, store.removed)
	}
}

// A session that runs for days must not keep every volume it ever made: the
// guard covers the create that names a volume and nothing after it.
func TestCollectTakesAVolumeEnsuredLongAgo(t *testing.T) {
	name := workspace.VolumeNameForID("", defaultShareID("/home/alice/project"))
	clk := &clock{t: time.Now()}
	guard := &Guard{clock: clk.now}
	ensure(t, guard, "/home/alice/project")

	store := &fakeVolumeStore{volumes: []Volume{managed(name, "alice")}}
	c := newCollector(store, "alice")
	c.Guard = guard

	clk.t = clk.t.Add(GuardWindow + time.Minute)
	removed, err := c.Collect(t.Context())
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if removed != 1 {
		t.Errorf("removed %d after the window, want 1: %v", removed, store.removed)
	}
}

// A volume this process never ensured (an earlier session's) is not spared,
// and the window can be set by the caller.
func TestCollectTakesAVolumeNeverEnsured(t *testing.T) {
	name := workspace.VolumeNameForID("", defaultShareID("/home/alice/project"))
	store := &fakeVolumeStore{volumes: []Volume{managed(name, "alice")}}
	c := newCollector(store, "alice")
	c.Guard = &Guard{}

	removed, err := c.Collect(t.Context())
	if err != nil || removed != 1 {
		t.Errorf("removed %d, err %v, want 1", removed, err)
	}
}

func TestGuardWindowOverride(t *testing.T) {
	clk := &clock{t: time.Now()}
	g := &Guard{Window: time.Minute, clock: clk.now}
	g.record("rd-a")
	if !g.exported("rd-a") {
		t.Error("not spared just after recording")
	}
	clk.t = clk.t.Add(2 * time.Minute)
	if g.exported("rd-a") {
		t.Error("still spared after the overridden window")
	}
}

// Recording prunes what has aged out, so the map stays bounded in a session
// that creates a thousand volumes.
func TestGuardForgetsWhatAgedOut(t *testing.T) {
	clk := &clock{t: time.Now()}
	g := &Guard{clock: clk.now}
	for i := range 100 {
		g.record(fmt.Sprintf("rd-%d", i))
	}
	clk.t = clk.t.Add(2 * GuardWindow)
	g.record("rd-new")
	if len(g.ensured) != 1 {
		t.Errorf("%d entries kept, want 1", len(g.ensured))
	}
}

// blockingVolumes runs a hook in the middle of EnsureVolume, which is the
// moment the volume exists and no container names it yet.
type blockingVolumes struct {
	inside func()
}

func (b *blockingVolumes) EnsureVolume(context.Context, string, map[string]string, map[string]string) error {
	if b.inside != nil {
		b.inside()
	}
	return nil
}

// A rewrite in progress holds the guard from registering the share to creating
// the volume, so a collection starting in that window waits rather than
// deciding on a half-built world.
//
// The recording is what saves the volume, and it happens INSIDE the held
// section, so without the lock a collector that listed the volume a moment
// earlier would still delete it.
func TestARewriteInProgressBlocksCollection(t *testing.T) {
	name := workspace.VolumeNameForID("", defaultShareID("/home/alice/project"))

	guard := &Guard{}

	store := &fakeVolumeStore{volumes: []Volume{managed(name, "alice")}}
	c := newCollector(store, "alice")
	c.Guard = guard

	collected := make(chan int, 1)
	volumes := &blockingVolumes{inside: func() {
		// The share is registered by now; a real Sharer does it one line
		// above. Collection must not have got past the guard.
		go func() {
			n, _ := c.Collect(context.Background())
			collected <- n
		}()
		select {
		case <-collected:
			t.Error("collection ran while a rewrite held the guard")
		case <-time.After(50 * time.Millisecond):
		}
	}}

	r := &Rewriter{Shares: &fakeSharer{}, Volumes: volumes, NFSPort: 30000, Guard: guard}
	body := []byte(`{"HostConfig":{"Binds":["/home/alice/project:/w"]}}`)
	if _, err := r.ContainerCreate(t.Context(), body); err != nil {
		t.Fatalf("ContainerCreate: %v", err)
	}

	select {
	case n := <-collected:
		if n != 0 {
			t.Errorf("collection removed %d volumes after the rewrite, want 0", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("collection never finished after the rewrite released the guard")
	}
	if len(store.removed) != 0 {
		t.Errorf("removed %v, want nothing", store.removed)
	}
}
