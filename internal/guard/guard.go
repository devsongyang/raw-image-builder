package guard

import (
	"fmt"
	"strings"
)

const GiB = 1024 * 1024 * 1024

type Partition struct {
	Number int
	Name   string
	FSType string
	Label  string
}

func CheckUbuntu2404NoVirtResize(commandLine string) error {
	lower := strings.ToLower(commandLine)
	if strings.Contains(lower, "virt-resize") {
		return fmt.Errorf("ubuntu-24.04 forbids virt-resize: partition numbers would be rewritten and GRUB prefix (hd0,gpt16) would break")
	}
	return nil
}

func CheckUbuntu2404NoPad10GiB(commandLine string) error {
	lower := strings.ToLower(commandLine)
	if strings.Contains(lower, "qemu-img create") && strings.Contains(lower, "10g") {
		return fmt.Errorf("ubuntu-24.04 forbids creating a 10 GiB padded raw image")
	}
	if strings.Contains(lower, "qemu-img resize") && (strings.Contains(lower, "10g") || strings.Contains(lower, "+10")) {
		return fmt.Errorf("ubuntu-24.04 forbids resizing the official image to 10 GiB")
	}
	return nil
}

func CheckUbuntu2404VirtualSize(virtualBytes int64) error {
	if virtualBytes < 1*GiB {
		return fmt.Errorf("ubuntu-24.04 work raw virtual size %d is < 1 GiB", virtualBytes)
	}
	if virtualBytes >= 10*GiB {
		return fmt.Errorf("ubuntu-24.04 work raw virtual size %d is >= 10 GiB; native size must be kept", virtualBytes)
	}
	return nil
}

func CheckUbuntu2404Partitions(parts []Partition) error {
	have := map[int]Partition{}
	for _, p := range parts {
		have[p.Number] = p
	}
	for _, n := range []int{1, 14, 15, 16} {
		if _, ok := have[n]; !ok {
			return fmt.Errorf("ubuntu-24.04 official GPT partition p%d is missing", n)
		}
	}
	if _, has2 := have[2]; has2 {
		if _, has3 := have[3]; has3 {
			if _, has4 := have[4]; has4 {
				if _, has14 := have[14]; !has14 {
					return fmt.Errorf("partition table looks renumbered to p1-p4; refusing to continue")
				}
			}
		}
	}
	if p, ok := have[1]; ok && p.Label != "" && p.Label != "cloudimg-rootfs" {
		return fmt.Errorf("p1 label is %q, expected cloudimg-rootfs", p.Label)
	}
	if p, ok := have[16]; ok && p.Label != "" && p.Label != "BOOT" {
		return fmt.Errorf("p16 label is %q, expected BOOT", p.Label)
	}
	if p, ok := have[15]; ok && p.Label != "" && p.Label != "UEFI" {
		return fmt.Errorf("p15 label is %q, expected UEFI", p.Label)
	}
	return nil
}

func CheckCloudInitInstance(isDir, isSymlink, exists bool) error {
	if isDir && !isSymlink {
		return fmt.Errorf("/var/lib/cloud/instance is a real directory; cloud-init first boot would fail")
	}
	_ = exists
	return nil
}

func CheckRenumberedGPT(partNumbers []int) error {
	have := map[int]bool{}
	for _, n := range partNumbers {
		have[n] = true
	}
	if have[2] && have[3] && have[4] && !have[14] {
		return fmt.Errorf("partition table looks renumbered to p1-p4")
	}
	return nil
}

func PlannedUbuntu2404Commands() []string {
	return []string{
		"qemu-img convert -p -O raw official.img work.raw",
		"qemu-img info work.raw",
		"virt-filesystems --long --parts --blkdevs --uuid --label -a official.img",
	}
}
