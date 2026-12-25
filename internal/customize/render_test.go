package customize

import (
	"strings"
	"testing"

	"github.com/devsongyang/openstack-image-builder/internal/params"
	"github.com/devsongyang/openstack-image-builder/internal/profile"
)

func load(t *testing.T, id string) (profile.Profile, params.Params) {
	t.Helper()
	profiles, err := profile.LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	p, err := profile.ByID(profiles, id)
	if err != nil {
		t.Fatal(err)
	}
	return p, params.Defaults(p)
}

func TestOpenEulerDracutAndCmdlineRendering(t *testing.T) {
	prof, prm := load(t, "openeuler-24.03-lts-sp4")
	uuid := "098424f8-99df-4aca-8b6e-66c82e167cbc"
	b, err := Render(prof, prm, uuid)
	if err != nil {
		t.Fatal(err)
	}
	script := b.Files["customize.sh"]
	for _, needle := range []string{
		"usermod -p '!' root",
		"hostname",
		"dracut -f --no-hostonly",
		"hostonly",
		uuid,
		"/proc/cmdline",
		"console=ttyS0",
	} {
		if !strings.Contains(script, needle) && !strings.Contains(b.Files["cloud-image-dracut.conf"], needle) && !strings.Contains(b.Files["guest-cmdline"], needle) {
			t.Errorf("openEuler render missing %q", needle)
		}
	}
	if !strings.Contains(b.Files["cloud-image-dracut.conf"], `hostonly="no"`) {
		t.Fatal("dracut conf must set hostonly=no")
	}
	if !strings.Contains(b.Files["guest-cmdline"], "root=UUID="+uuid) {
		t.Fatal("guest cmdline must use guest root UUID")
	}
	if strings.Contains(b.Files["guest-cmdline"], "BOOT_IMAGE=") {
		t.Fatal("guest cmdline must not contain host BOOT_IMAGE")
	}
	plan := BindGuestCmdlinePlan("/tmp/guest-cmdline", "/mnt/guest")
	joined := strings.Join(plan, "\n")
	if !strings.Contains(joined, "mount --bind") || !strings.Contains(joined, "/proc/cmdline") {
		t.Fatalf("cmdline bind plan incomplete: %s", joined)
	}
}

func TestRockySELinuxRelabelStep(t *testing.T) {
	prof, prm := load(t, "rocky-10.3")
	if !prof.SELinuxRelabel {
		t.Fatal("rocky profile must require selinux relabel")
	}
	b, err := Render(prof, prm, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.Files["customize.sh"], "SELinux") && !strings.Contains(strings.Join(SELinuxRelabelPlan("/tmp/rocky.raw"), "\n"), "selinux-relabel") {
		t.Fatal("expected selinux-relabel plan")
	}
	plan := strings.Join(SELinuxRelabelPlan("/data/rocky-10.3-work.raw"), "\n")
	if !strings.Contains(plan, "selinux-relabel") || !strings.Contains(plan, "/.autorelabel") {
		t.Fatalf("relabel plan = %s", plan)
	}
	if strings.Contains(b.Files["customize.sh"], "/.autorelabel") && strings.Contains(b.Files["customize.sh"], "touch /.autorelabel") {
		t.Fatal("must not leave /.autorelabel")
	}
}

func TestUbuntuCustomizeKeepsOfficialSourcesAndNoPassword(t *testing.T) {
	prof, prm := load(t, "ubuntu-24.04")
	b, err := Render(prof, prm, "")
	if err != nil {
		t.Fatal(err)
	}
	script := b.Files["customize.sh"]
	if strings.Contains(script, "mirror.example.com") {
		t.Fatal("final Ubuntu image must keep official apt sources")
	}
	if strings.Contains(strings.ToLower(script), "chpasswd") || strings.Contains(script, "echo root:") {
		t.Fatal("must never embed a root password")
	}
	if !strings.Contains(script, "cloudimg") && !strings.Contains(script, "cloud-guest-utils") {
		t.Fatal("expected cloud-guest-utils install")
	}
	if !strings.Contains(script, "stub-resolv.conf") {
		t.Fatal("must restore systemd-resolved stub")
	}
}
