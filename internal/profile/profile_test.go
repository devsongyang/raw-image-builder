package profile

import "testing"

func TestLoadEmbeddedAndValidate(t *testing.T) {
	profiles, err := LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 4 {
		t.Fatalf("expected 4 profiles, got %d", len(profiles))
	}
	ids := map[string]bool{}
	for _, p := range profiles {
		ids[p.ID] = true
		if err := p.Validate(); err != nil {
			t.Errorf("%s: %v", p.ID, err)
		}
	}
	for _, id := range []string{"ubuntu-24.04", "ubuntu-26.04", "rocky-10.3", "openeuler-24.03-lts-sp4"} {
		if !ids[id] {
			t.Errorf("missing profile %s", id)
		}
	}
	def := Default(profiles)
	if def.ID != "ubuntu-24.04" {
		t.Fatalf("default profile = %s", def.ID)
	}
}

func TestUbuntu2404GuardFlags(t *testing.T) {
	profiles, err := LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	p, err := ByID(profiles, "ubuntu-24.04")
	if err != nil {
		t.Fatal(err)
	}
	if !p.ForbidVirtResize || !p.ForbidPad10GiB {
		t.Fatal("ubuntu-24.04 must forbid virt-resize and 10GiB pad")
	}
}
