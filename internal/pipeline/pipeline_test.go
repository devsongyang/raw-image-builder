package pipeline

import (
	"testing"
	"time"

	"github.com/devsongyang/openstack-image-builder/internal/params"
	"github.com/devsongyang/openstack-image-builder/internal/profile"
	"github.com/devsongyang/openstack-image-builder/internal/runstore"
)

func TestDryRunFullWizard(t *testing.T) {
	profiles, err := profile.LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	m := New(dir, profiles, true)
	prof := profile.Default(profiles)
	p := params.Defaults(prof)
	p.DryRun = true
	st, err := m.CreateRun(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(st.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		cur, err := m.Store.Load(st.ID)
		if err != nil {
			t.Fatal(err)
		}
		if cur.Status == runstore.StatusSucceeded {
			if !cur.Ready || cur.Glance == nil || cur.Verdict == nil || !cur.Verdict.Pass {
				t.Fatalf("dry-run finished without ready PASS: %+v", cur)
			}
			if len(cur.Artifact.Screenshots) != 3 {
				t.Fatalf("expected 3 screenshots, got %d", len(cur.Artifact.Screenshots))
			}
			// A second run must start after cleanup released the manager lock.
			st2, err := m.CreateRun(p)
			if err != nil {
				t.Fatal(err)
			}
			if err := m.Start(st2.ID); err != nil {
				t.Fatalf("second dry-run failed to start: %v", err)
			}
			deadline2 := time.Now().Add(15 * time.Second)
			for time.Now().Before(deadline2) {
				cur2, err := m.Store.Load(st2.ID)
				if err != nil {
					t.Fatal(err)
				}
				if cur2.Status == runstore.StatusSucceeded {
					return
				}
				if cur2.Status == runstore.StatusFailed {
					t.Fatalf("second dry-run failed: %s", cur2.Error)
				}
				time.Sleep(100 * time.Millisecond)
			}
			t.Fatal("second dry-run timed out")
		}
		if cur.Status == runstore.StatusFailed {
			t.Fatalf("dry-run failed: %s", cur.Error)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("dry-run timed out")
}
