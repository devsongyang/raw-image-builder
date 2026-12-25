package checksum

import "testing"

func TestLookupExpectedFormats(t *testing.T) {
	ubuntu := "04e8f2461a16a44e78a370284471f29616cdd9baf1893df25807b71f985b6c94 *ubuntu-24.04-server-cloudimg-amd64.img\n"
	h, err := LookupExpected(ubuntu, "ubuntu-24.04-server-cloudimg-amd64.img")
	if err != nil || h != "04e8f2461a16a44e78a370284471f29616cdd9baf1893df25807b71f985b6c94" {
		t.Fatalf("ubuntu: %s %v", h, err)
	}
	rocky := "SHA256 (Rocky-10-GenericCloud-Base-10.3-20261112.0.x86_64.qcow2) = 68eae06d402c8b19e7dca06e85bdc43a3476089afa3ee20d93d0d43cf9871e9e\n"
	h, err = LookupExpected(rocky, "Rocky-10-GenericCloud-Base-10.3-20261112.0.x86_64.qcow2")
	if err != nil || h != "68eae06d402c8b19e7dca06e85bdc43a3476089afa3ee20d93d0d43cf9871e9e" {
		t.Fatalf("rocky: %s %v", h, err)
	}
	oe := "02bf2efa55b1c921ad3c8c5c563bd12cd601892d9906a1167b67254f884282b2  openEuler-24.03-LTS-SP4-x86_64.qcow2.xz\n"
	h, err = LookupExpected(oe, "openEuler-24.03-LTS-SP4-x86_64.qcow2.xz")
	if err != nil || h != "02bf2efa55b1c921ad3c8c5c563bd12cd601892d9906a1167b67254f884282b2" {
		t.Fatalf("openeuler: %s %v", h, err)
	}
}
