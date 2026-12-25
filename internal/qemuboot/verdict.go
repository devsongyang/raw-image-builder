package qemuboot

import (
	"fmt"
	"regexp"
	"strings"
)

type Verdict struct {
	Pass       bool     `json:"pass"`
	Message    string   `json:"message"`
	Reasons    []string `json:"reasons"`
	HasKernel  bool     `json:"hasKernel"`
	HasWelcome bool     `json:"hasWelcome"`
}

var (
	reGrubRescue      = regexp.MustCompile(`(?i)grub rescue`)
	reNoSuchPartition = regexp.MustCompile(`(?i)no such partition`)
	reLinuxVersion    = regexp.MustCompile(`Linux version\s+[0-9]+\.`)
	reLinux6          = regexp.MustCompile(`Linux version\s+6\.`)
)

func EvaluateSerial(serial, welcome string) Verdict {
	v := Verdict{}
	if reGrubRescue.MatchString(serial) {
		v.Reasons = append(v.Reasons, "serial contains grub rescue")
	}
	if reNoSuchPartition.MatchString(serial) {
		v.Reasons = append(v.Reasons, "serial contains no such partition")
	}
	v.HasKernel = reLinuxVersion.MatchString(serial)
	if welcome == "" {
		welcome = "Welcome to Example Cloud Elastic Compute Service !"
	}
	v.HasWelcome = strings.Contains(serial, welcome)
	if len(v.Reasons) > 0 || !v.HasKernel {
		if !v.HasKernel {
			v.Reasons = append(v.Reasons, "no Linux version kernel boot marker on serial")
		}
		v.Pass = false
		v.Message = "FAIL: BIOS boot verification did not show a kernel. " + strings.Join(v.Reasons, "; ")
		return v
	}
	v.Pass = true
	marker := "Linux version"
	if reLinux6.MatchString(serial) {
		marker = "Linux version 6."
	}
	v.Message = fmt.Sprintf("PASS: kernel started over SeaBIOS/serial (%s).", marker)
	if v.HasWelcome {
		v.Message += " Welcome banner seen on serial."
	}
	return v
}
