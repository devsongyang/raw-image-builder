package nbdutil

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/devsongyang/openstack-image-builder/internal/cleanup"
	"github.com/devsongyang/openstack-image-builder/internal/execx"
	"github.com/devsongyang/openstack-image-builder/internal/guard"
)

func Modprobe(ctx context.Context, log execx.Logger) error {
	return execx.Run(ctx, log, "modprobe", "nbd", "max_part=16")
}

func PickFree(log execx.Logger) (string, error) {
	for i := 0; i < 16; i++ {
		dev := fmt.Sprintf("/dev/nbd%d", i)
		if _, err := os.Stat(dev); err != nil {
			continue
		}
		sizeOut, _ := exec.Command("blockdev", "--getsize64", dev).Output()
		size := strings.TrimSpace(string(sizeOut))
		pidPath := fmt.Sprintf("/sys/block/nbd%d/pid", i)
		_, pidErr := os.Stat(pidPath)
		if (size == "" || size == "0") && pidErr != nil {
			if log != nil {
				log("selected free nbd device " + dev)
			}
			return dev, nil
		}
	}
	return "", fmt.Errorf("no free /dev/nbdX device")
}

func Connect(ctx context.Context, log execx.Logger, nbd, raw string, readOnly bool) error {
	_ = exec.Command("qemu-nbd", "-d", nbd).Run()
	time.Sleep(500 * time.Millisecond)
	args := []string{"--connect=" + nbd, "--format=raw"}
	if readOnly {
		args = append(args, "--read-only")
	}
	args = append(args, raw)
	if err := execx.Run(ctx, log, "qemu-nbd", args...); err != nil {
		return err
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		_ = exec.Command("partx", "--update", nbd).Run()
		_ = exec.Command("partprobe", nbd).Run()
		_ = exec.Command("udevadm", "settle").Run()
		if _, err := os.Stat(nbd + "p1"); err == nil {
			return nil
		}
		time.Sleep(400 * time.Millisecond)
	}
	return fmt.Errorf("nbd partitions did not appear on %s", nbd)
}

func Disconnect(log execx.Logger, nbd string) {
	if log != nil {
		log("qemu-nbd -d " + nbd)
	}
	_ = exec.Command("qemu-nbd", "-d", nbd).Run()
}

func ListPartitions(nbd string) ([]guard.Partition, error) {
	var parts []guard.Partition
	base := filepath.Base(nbd)
	for i := 1; i <= 16; i++ {
		dev := fmt.Sprintf("%sp%d", nbd, i)
		if _, err := os.Stat(dev); err != nil {
			continue
		}
		p := guard.Partition{Number: i, Name: base + "p" + strconv.Itoa(i)}
		if out, err := exec.Command("blkid", "-s", "TYPE", "-o", "value", dev).Output(); err == nil {
			p.FSType = strings.TrimSpace(string(out))
		}
		if out, err := exec.Command("blkid", "-s", "LABEL", "-o", "value", dev).Output(); err == nil {
			p.Label = strings.TrimSpace(string(out))
		}
		parts = append(parts, p)
	}
	return parts, nil
}

func Mount(ctx context.Context, sess *cleanup.Session, log execx.Logger, src, dst, opts string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	args := []string{}
	if opts != "" {
		args = append(args, "-o", opts)
	}
	args = append(args, src, dst)
	if err := execx.Run(ctx, log, "mount", args...); err != nil {
		return err
	}
	sess.TrackMount(dst)
	return nil
}

func Bind(ctx context.Context, sess *cleanup.Session, log execx.Logger, src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	if err := execx.Run(ctx, log, "mount", "--bind", src, dst); err != nil {
		return err
	}
	sess.TrackMount(dst)
	return nil
}

func BindMountRuntime(ctx context.Context, sess *cleanup.Session, log execx.Logger, mnt string) error {
	for _, pair := range [][2]string{
		{"/dev", filepath.Join(mnt, "dev")},
		{"/dev/pts", filepath.Join(mnt, "dev/pts")},
		{"/proc", filepath.Join(mnt, "proc")},
		{"/sys", filepath.Join(mnt, "sys")},
		{"/run", filepath.Join(mnt, "run")},
	} {
		if err := Bind(ctx, sess, log, pair[0], pair[1]); err != nil {
			return err
		}
	}
	return nil
}
