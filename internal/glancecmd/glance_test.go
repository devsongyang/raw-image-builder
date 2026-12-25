package glancecmd

import (
	"strings"
	"testing"
)

func TestGenerateWithoutTrait(t *testing.T) {
	c := Generate(Input{
		ImageName:   "ubuntu-server(24.04_6.8.0-151-generic)",
		RawPath:     "/root/image-build/runs/x/ubuntu-24.04-work.raw",
		MinDisk:     10,
		MinRAM:      1024,
		Project:     "images",
		Description: "Ubuntu Server 24.04 - 6.8.0-151-generic",
	})
	if !strings.Contains(c.LoadEnv, "openstack-admin") || !strings.Contains(c.LoadEnv, "admin-openrc.sh") {
		t.Fatal("missing OpenStack env loading")
	}
	for _, needle := range []string{
		"openstack image create",
		"--disk-format raw --container-format bare",
		"--min-disk 10 --min-ram 1024",
		"hw_disk_bus=virtio",
		"hw_scsi_model=virtio-scsi",
		"hw_qemu_guest_agent=yes",
		"os_type=linux",
		"os_admin_user=root",
		"--shared --project images",
	} {
		if !strings.Contains(c.Create, needle) {
			t.Errorf("create command missing %q\n%s", needle, c.Create)
		}
	}
	if strings.Contains(c.Create, "trait:") {
		t.Fatal("trait should be absent")
	}
	if c.Protect != "openstack image set --protected <IMAGE_ID>" {
		t.Fatalf("protect = %s", c.Protect)
	}
}

func TestGenerateWithCPUTrait(t *testing.T) {
	c := Generate(Input{
		ImageName:   "rocky-server(10.3_kernel)",
		RawPath:     "/tmp/rocky.raw",
		MinDisk:     10,
		MinRAM:      1024,
		Project:     "images",
		Description: "Rocky Linux 10.3",
		CPUTrait:    "trait:CUSTOM_CPU_XEON_6226R=required",
	})
	if !strings.Contains(c.Create, "trait:CUSTOM_CPU_XEON_6226R=required") {
		t.Fatalf("missing trait:\n%s", c.Create)
	}
}
