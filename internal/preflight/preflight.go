package preflight

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/devsongyang/openstack-image-builder/internal/params"
	"github.com/devsongyang/openstack-image-builder/internal/profile"
	"github.com/devsongyang/openstack-image-builder/internal/runstore"
)

type Options struct {
	WorkDir string
	LockHeld bool
	DryRun  bool
}

func Run(prof profile.Profile, p params.Params, opt Options) []runstore.CheckResult {
	var out []runstore.CheckResult
	bins := append([]string{}, prof.RequiredBinaries...)
	bins = append(bins, "losetup", "lsblk", "parted")
	seen := map[string]bool{}
	for _, b := range bins {
		if seen[b] {
			continue
		}
		seen[b] = true
		path, err := exec.LookPath(b)
		ok := err == nil
		detail := path
		if !ok {
			detail = "not found in PATH"
		}
		if opt.DryRun && !ok {
			out = append(out, runstore.CheckResult{Name: "binary:" + b, OK: true, Skipped: true, Detail: "dry-run: missing binary tolerated (" + detail + ")"})
			continue
		}
		out = append(out, runstore.CheckResult{Name: "binary:" + b, OK: ok, Detail: detail})
	}

	work := opt.WorkDir
	if work == "" {
		work = "/root/image-build"
	}
	if err := os.MkdirAll(work, 0o755); err != nil && !opt.DryRun {
		out = append(out, runstore.CheckResult{Name: "workdir", OK: false, Detail: err.Error()})
	} else {
		var st syscall.Statfs_t
		if err := syscall.Statfs(work, &st); err != nil {
			if opt.DryRun {
				out = append(out, runstore.CheckResult{Name: "disk-space", OK: true, Skipped: true, Detail: "dry-run: " + err.Error()})
			} else {
				out = append(out, runstore.CheckResult{Name: "disk-space", OK: false, Detail: err.Error()})
			}
		} else {
			free := st.Bavail * uint64(st.Bsize)
			need := uint64(20) * 1024 * 1024 * 1024
			if prof.ID == "openeuler-24.03-lts-sp4" {
				need = uint64(90) * 1024 * 1024 * 1024
			}
			ok := free >= need
			detail := fmt.Sprintf("free %.1f GiB in %s (need %.0f GiB)", float64(free)/(1<<30), work, float64(need)/(1<<30))
			if opt.DryRun && !ok {
				out = append(out, runstore.CheckResult{Name: "disk-space", OK: true, Skipped: true, Detail: "dry-run: " + detail})
			} else {
				out = append(out, runstore.CheckResult{Name: "disk-space", OK: ok, Detail: detail})
			}
		}
	}

	nbdOK := false
	nbdDetail := "no free /dev/nbd* device"
	for i := 0; i < 16; i++ {
		dev := fmt.Sprintf("/dev/nbd%d", i)
		if _, err := os.Stat(dev); err == nil {
			nbdOK = true
			nbdDetail = "found " + dev
			break
		}
	}
	if opt.DryRun && !nbdOK {
		out = append(out, runstore.CheckResult{Name: "nbd-devices", OK: true, Skipped: true, Detail: "dry-run: /dev/nbd not required"})
	} else {
		out = append(out, runstore.CheckResult{Name: "nbd-devices", OK: nbdOK, Detail: nbdDetail})
	}

	for _, ca := range []struct{ name, path string }{{"ca-root", p.CACertRoot}, {"ca-cloud", p.CACertCloud}} {
		f, err := os.Open(ca.path)
		ok := err == nil
		detail := ca.path
		if ok {
			f.Close()
		} else {
			detail = err.Error()
		}
		if opt.DryRun && !ok {
			out = append(out, runstore.CheckResult{Name: ca.name, OK: true, Skipped: true, Detail: "dry-run: CA file not required (" + ca.path + ")"})
			continue
		}
		out = append(out, runstore.CheckResult{Name: ca.name, OK: ok, Detail: detail})
	}

	if opt.LockHeld {
		out = append(out, runstore.CheckResult{Name: "build-lock", OK: false, Detail: "another build is running"})
	} else {
		out = append(out, runstore.CheckResult{Name: "build-lock", OK: true, Detail: "no conflicting active build"})
	}

	if !opt.DryRun && os.Geteuid() != 0 {
		out = append(out, runstore.CheckResult{Name: "root", OK: false, Detail: "real builds require root for qemu-nbd and chroot"})
	} else if opt.DryRun {
		out = append(out, runstore.CheckResult{Name: "root", OK: true, Skipped: true, Detail: "dry-run: root not required"})
	} else {
		out = append(out, runstore.CheckResult{Name: "root", OK: true, Detail: "running as root"})
	}

	_ = filepath.Separator
	_ = strings.TrimSpace
	return out
}

func AllOK(results []runstore.CheckResult) bool {
	for _, r := range results {
		if !r.OK {
			return false
		}
	}
	return true
}
