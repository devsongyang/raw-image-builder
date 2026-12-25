package qemuboot

import "testing"

func TestEvaluateSerialPass(t *testing.T) {
	serial := "SeaBIOS\nLinux version 6.8.0-151-generic\nWelcome to Example Cloud Elastic Compute Service !\n"
	v := EvaluateSerial(serial, "")
	if !v.Pass {
		t.Fatalf("expected PASS, got %s", v.Message)
	}
	if !v.HasWelcome {
		t.Fatal("expected welcome banner")
	}
}

func TestEvaluateSerialKernel7(t *testing.T) {
	v := EvaluateSerial("Linux version 7.0.0-44-generic", "")
	if !v.Pass {
		t.Fatalf("kernel 7 should pass with matching marker: %s", v.Message)
	}
}

func TestEvaluateSerialFailGrubRescue(t *testing.T) {
	v := EvaluateSerial("error: no such partition\ngrub rescue>", "")
	if v.Pass {
		t.Fatal("grub rescue must FAIL")
	}
}

func TestEvaluateSerialFailNoKernel(t *testing.T) {
	v := EvaluateSerial("Booting from Hard Disk...", "")
	if v.Pass {
		t.Fatal("missing kernel marker must FAIL")
	}
}
