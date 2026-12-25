package params

import (
	"testing"

	"github.com/devsongyang/openstack-image-builder/internal/profile"
)

func TestDefaultsAndValidate(t *testing.T) {
	profiles, err := profile.LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := profile.ByID(profiles, "ubuntu-24.04")
	d := Defaults(p)
	if err := d.Validate(p); err != nil {
		t.Fatal(err)
	}
	d.CPUTrait = "not-a-trait"
	if err := d.Validate(p); err == nil {
		t.Fatal("invalid trait should fail")
	}
}
