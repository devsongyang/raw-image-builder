package runstore

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/devsongyang/openstack-image-builder/internal/params"
)

func TestStatePersistence(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	st := &State{
		ID:          "run-1",
		CreatedAt:   time.Now(),
		Status:      StatusRunning,
		CurrentStep: 3,
		DryRun:      true,
		Params:      params.Params{ProfileID: "ubuntu-24.04", ImageName: "demo"},
		Steps:       DefaultSteps(),
	}
	if err := s.Create(st); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendLog("run-1", 3, "hello convert"); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.Load("run-1")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.CurrentStep != 3 || loaded.Params.ImageName != "demo" {
		t.Fatalf("loaded state mismatch: %+v", loaded)
	}
	log, err := s.ReadLog("run-1", 3)
	if err != nil {
		t.Fatal(err)
	}
	if log != "hello convert\n" {
		t.Fatalf("log = %q", log)
	}
	if _, err := os.Stat(filepath.Join(dir, "runs", "run-1", "state.json")); err != nil {
		t.Fatal(err)
	}
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("list len = %d", len(list))
	}
}
