package params

import (
	"fmt"
	"net"
	"strings"

	"github.com/devsongyang/openstack-image-builder/internal/profile"
)

const (
	DefaultWelcome     = "Welcome to Example Cloud Elastic Compute Service !"
	DefaultProject     = "images"
	DefaultMinRAM      = 1024
	DefaultCACertRoot   = "/root/image-build/OrgRootCA.crt"
	DefaultCACertCloud   = "/root/image-build/CloudCA.crt"
	MOTDAppend         = "append"
	MOTDBannerOnly        = "banner-only"
	VariantStandard40G = "40g"
	VariantShrink8G    = "8g"
)

var DefaultDNS = []string{"192.0.2.10", "192.0.2.11"}

type Params struct {
	ProfileID              string   `json:"profileId"`
	ImageURL               string   `json:"imageURL"`
	ChecksumURL            string   `json:"checksumURL"`
	LocalImagePath         string   `json:"localImagePath"`
	ImageName              string   `json:"imageName"`
	Description            string   `json:"description"`
	CACertRoot              string   `json:"caCertRoot"`
	CACertCloud         string   `json:"caCertCloud"`
	DNSServers             []string `json:"dnsServers"`
	WelcomeBanner          string   `json:"welcomeBanner"`
	MOTDStyle              string   `json:"motdStyle"`
	AllowRootPasswordLogin bool     `json:"allowRootPasswordLogin"`
	GlanceProject          string   `json:"glanceProject"`
	MinDisk                int      `json:"minDisk"`
	MinRAM                 int      `json:"minRam"`
	CPUTrait               string   `json:"cpuTrait"`
	OpenEulerVariant       string   `json:"openEulerVariant"`
	DryRun                 bool     `json:"dryRun"`
	PauseBetweenSteps      bool     `json:"pauseBetweenSteps"`
}

func Defaults(p profile.Profile) Params {
	return Params{
		ProfileID:              p.ID,
		ImageURL:               p.ImageURL,
		ChecksumURL:            p.ChecksumURL,
		ImageName:              p.GlanceNameHint,
		Description:            p.DescriptionHint,
		CACertRoot:              DefaultCACertRoot,
		CACertCloud:         DefaultCACertCloud,
		DNSServers:             append([]string(nil), DefaultDNS...),
		WelcomeBanner:          DefaultWelcome,
		MOTDStyle:              MOTDAppend,
		AllowRootPasswordLogin: true,
		GlanceProject:          DefaultProject,
		MinDisk:                p.MinDisk,
		MinRAM:                 p.MinRAM,
		OpenEulerVariant:       VariantStandard40G,
		DryRun:                 false,
		PauseBetweenSteps:      false,
	}
}

func (p Params) ApplyProfile(prof profile.Profile) Params {
	out := p
	if out.ProfileID == "" {
		out.ProfileID = prof.ID
	}
	if out.ImageURL == "" {
		out.ImageURL = prof.ImageURL
	}
	if out.ChecksumURL == "" {
		out.ChecksumURL = prof.ChecksumURL
	}
	if out.ImageName == "" {
		out.ImageName = prof.GlanceNameHint
	}
	if out.Description == "" {
		out.Description = prof.DescriptionHint
	}
	if out.CACertRoot == "" {
		out.CACertRoot = DefaultCACertRoot
	}
	if out.CACertCloud == "" {
		out.CACertCloud = DefaultCACertCloud
	}
	if len(out.DNSServers) == 0 {
		out.DNSServers = append([]string(nil), DefaultDNS...)
	}
	if out.WelcomeBanner == "" {
		out.WelcomeBanner = DefaultWelcome
	}
	if out.MOTDStyle == "" {
		out.MOTDStyle = MOTDAppend
	}
	if out.GlanceProject == "" {
		out.GlanceProject = DefaultProject
	}
	if out.MinRAM == 0 {
		out.MinRAM = prof.MinRAM
	}
	if out.OpenEulerVariant == "" {
		out.OpenEulerVariant = VariantStandard40G
	}
	if out.MinDisk == 0 {
		out.MinDisk = prof.MinDisk
		if prof.ID == "openeuler-24.03-lts-sp4" && out.OpenEulerVariant == VariantShrink8G {
			out.MinDisk = 10
		}
	}
	return out
}

func (p Params) Validate(prof profile.Profile) error {
	if p.ProfileID != prof.ID {
		return fmt.Errorf("profileId %q does not match loaded profile %q", p.ProfileID, prof.ID)
	}
	if strings.TrimSpace(p.ImageName) == "" {
		return fmt.Errorf("target image name is required")
	}
	if p.LocalImagePath == "" && strings.TrimSpace(p.ImageURL) == "" {
		return fmt.Errorf("image URL or local image path is required")
	}
	if p.LocalImagePath == "" && strings.TrimSpace(p.ChecksumURL) == "" {
		return fmt.Errorf("SHA256SUMS URL is required unless a local image is provided")
	}
	if p.MOTDStyle != MOTDAppend && p.MOTDStyle != MOTDBannerOnly {
		return fmt.Errorf("motdStyle must be %s or %s", MOTDAppend, MOTDBannerOnly)
	}
	if p.MinDisk <= 0 || p.MinRAM <= 0 {
		return fmt.Errorf("minDisk and minRam must be > 0")
	}
	if strings.TrimSpace(p.GlanceProject) == "" {
		return fmt.Errorf("glance project is required")
	}
	if strings.TrimSpace(p.WelcomeBanner) == "" {
		return fmt.Errorf("welcome banner is required")
	}
	for _, dns := range p.DNSServers {
		if net.ParseIP(strings.TrimSpace(dns)) == nil {
			return fmt.Errorf("invalid DNS server %q", dns)
		}
	}
	if p.CPUTrait != "" {
		if !strings.HasPrefix(p.CPUTrait, "trait:") || !strings.Contains(p.CPUTrait, "=") {
			return fmt.Errorf("cpuTrait must look like trait:CUSTOM_CPU_XEON_6226R=required")
		}
	}
	if prof.ID == "openeuler-24.03-lts-sp4" {
		if p.OpenEulerVariant != VariantStandard40G && p.OpenEulerVariant != VariantShrink8G {
			return fmt.Errorf("openEuler variant must be 40g or 8g")
		}
	}
	lowerName := strings.ToLower(p.ImageName + " " + p.Description)
	for _, banned := range []string{"password=", "passwd=", "-----begin", "ssh-rsa", "token="} {
		if strings.Contains(lowerName, banned) {
			return fmt.Errorf("image name/description must not contain secrets")
		}
	}
	return nil
}

func (p Params) EffectiveMinDisk(prof profile.Profile) int {
	if p.MinDisk > 0 {
		return p.MinDisk
	}
	if prof.ID == "openeuler-24.03-lts-sp4" && p.OpenEulerVariant == VariantShrink8G {
		return 10
	}
	return prof.MinDisk
}
