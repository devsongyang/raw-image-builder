package cleanup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanupLifecycle(t *testing.T) {
	var lines []string
	s := New(func(line string) { lines = append(lines, line) }, true)
	s.TrackMount("/tmp/mnt/boot")
	s.TrackMount("/tmp/mnt")
	s.TrackNBD("/dev/nbd3")
	s.TrackQEMU(4242)
	called := 0
	s.TrackFunc(func() { called++ })
	snap := s.Snapshot()
	if len(snap) != 4 {
		t.Fatalf("snapshot = %#v", snap)
	}
	s.Cleanup()
	s.Cleanup() // idempotent
	if called != 1 {
		t.Fatalf("extra cleanup called %d", called)
	}
	foundNBD, foundQEMU, foundMount := false, false, false
	for _, line := range lines {
		if line == "cleanup: qemu-nbd -d /dev/nbd3" {
			foundNBD = true
		}
		if line == "cleanup: stopping QEMU pid 4242" {
			foundQEMU = true
		}
		if line == "cleanup: umount /tmp/mnt" {
			foundMount = true
		}
	}
	if !foundNBD || !foundQEMU || !foundMount {
		t.Fatalf("cleanup logs incomplete: %v", lines)
	}
}

func TestLockExclusive(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lock")
	f1, err := WriteLockFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteLockFile(path); err == nil {
		t.Fatal("second lock should fail")
	}
	UnlockFile(f1)
	f2, err := WriteLockFile(path)
	if err != nil {
		t.Fatal(err)
	}
	UnlockFile(f2)
	_ = os.Remove(path)
}
