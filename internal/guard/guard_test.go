package guard

import "testing"

func TestUbuntu2404RejectsVirtResizeAndPad(t *testing.T) {
	if err := CheckUbuntu2404NoVirtResize("virt-resize --expand /dev/sda1 in out"); err == nil {
		t.Fatal("expected virt-resize to be rejected")
	}
	if err := CheckUbuntu2404NoVirtResize("qemu-img convert -O raw a b"); err != nil {
		t.Fatal(err)
	}
	if err := CheckUbuntu2404NoPad10GiB("qemu-img create -f raw work.raw 10G"); err == nil {
		t.Fatal("expected 10G create to be rejected")
	}
	for _, cmd := range PlannedUbuntu2404Commands() {
		if err := CheckUbuntu2404NoVirtResize(cmd); err != nil {
			t.Fatal(err)
		}
		if err := CheckUbuntu2404NoPad10GiB(cmd); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUbuntu2404VirtualSizeWindow(t *testing.T) {
	if err := CheckUbuntu2404VirtualSize(int64(3.5 * GiB)); err != nil {
		t.Fatal(err)
	}
	if err := CheckUbuntu2404VirtualSize(1 * GiB); err != nil {
		t.Fatal(err)
	}
	if err := CheckUbuntu2404VirtualSize(10 * GiB); err == nil {
		t.Fatal("10 GiB must be rejected")
	}
	if err := CheckUbuntu2404VirtualSize(512 * 1024 * 1024); err == nil {
		t.Fatal("<1 GiB must be rejected")
	}
}

func TestUbuntu2404OfficialPartitions(t *testing.T) {
	ok := []Partition{
		{Number: 1, Label: "cloudimg-rootfs"},
		{Number: 14},
		{Number: 15, Label: "UEFI"},
		{Number: 16, Label: "BOOT"},
	}
	if err := CheckUbuntu2404Partitions(ok); err != nil {
		t.Fatal(err)
	}
	renumbered := []Partition{{Number: 1}, {Number: 2}, {Number: 3}, {Number: 4}}
	if err := CheckUbuntu2404Partitions(renumbered); err == nil {
		t.Fatal("renumbered p1-p4 must fail")
	}
	missing16 := []Partition{{Number: 1}, {Number: 14}, {Number: 15}}
	if err := CheckUbuntu2404Partitions(missing16); err == nil {
		t.Fatal("missing p16 must fail")
	}
}

func TestCloudInitInstanceDirectory(t *testing.T) {
	if err := CheckCloudInitInstance(true, false, true); err == nil {
		t.Fatal("real directory must fail")
	}
	if err := CheckCloudInitInstance(false, true, true); err != nil {
		t.Fatal(err)
	}
	if err := CheckCloudInitInstance(false, false, false); err != nil {
		t.Fatal(err)
	}
}
