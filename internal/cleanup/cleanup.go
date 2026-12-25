package cleanup

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
)

type Resource struct {
	Kind string
	Path string
	PID  int
}

type Session struct {
	mu        sync.Mutex
	mounts    []string
	nbd       string
	qemuPID   int
	extra     []func()
	cleaned   bool
	logf      func(string)
	dryRun    bool
	workMount string
}

func New(logf func(string), dryRun bool) *Session {
	if logf == nil {
		logf = func(string) {}
	}
	return &Session{logf: logf, dryRun: dryRun}
}

func (s *Session) TrackMount(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mounts = append(s.mounts, path)
}

func (s *Session) TrackNBD(dev string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nbd = dev
}

func (s *Session) TrackQEMU(pid int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.qemuPID = pid
}

func (s *Session) TrackFunc(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.extra = append(s.extra, fn)
}

func (s *Session) Snapshot() []Resource {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Resource
	for _, m := range s.mounts {
		out = append(out, Resource{Kind: "mount", Path: m})
	}
	if s.nbd != "" {
		out = append(out, Resource{Kind: "nbd", Path: s.nbd})
	}
	if s.qemuPID > 0 {
		out = append(out, Resource{Kind: "qemu", PID: s.qemuPID})
	}
	return out
}

func (s *Session) Cleanup() {
	s.mu.Lock()
	if s.cleaned {
		s.mu.Unlock()
		return
	}
	s.cleaned = true
	mounts := append([]string(nil), s.mounts...)
	nbd := s.nbd
	pid := s.qemuPID
	extra := append([]func(){}, s.extra...)
	dry := s.dryRun
	s.mu.Unlock()

	s.logf("cleanup: starting guaranteed cleanup")
	if pid > 0 {
		s.logf(fmt.Sprintf("cleanup: stopping QEMU pid %d", pid))
		if !dry {
			_ = syscall.Kill(pid, syscall.SIGTERM)
			_, _ = syscall.Wait4(pid, nil, syscall.WNOHANG, nil)
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	for i := len(extra) - 1; i >= 0; i-- {
		extra[i]()
	}
	for i := len(mounts) - 1; i >= 0; i-- {
		m := mounts[i]
		s.logf("cleanup: umount " + m)
		if !dry {
			_ = exec.Command("umount", "-l", m).Run()
		}
	}
	if nbd != "" {
		s.logf("cleanup: qemu-nbd -d " + nbd)
		if !dry {
			_ = exec.Command("qemu-nbd", "-d", nbd).Run()
		}
	}
	s.logf("cleanup: done")
}

func (s *Session) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleaned = false
	s.mounts = nil
	s.nbd = ""
	s.qemuPID = 0
	s.extra = nil
}

func WriteLockFile(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("another build holds lock %s", path)
	}
	return f, nil
}

func UnlockFile(f *os.File) {
	if f == nil {
		return
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	_ = f.Close()
}
