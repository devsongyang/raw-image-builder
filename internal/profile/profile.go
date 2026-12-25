package profile

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed all:data
var embedded embed.FS

type Variant struct {
	ID          string `yaml:"id" json:"id"`
	DisplayName string `yaml:"displayName" json:"displayName"`
	MinDisk     int    `yaml:"minDisk" json:"minDisk"`
	Shrink      bool   `yaml:"shrink" json:"shrink"`
}

type Profile struct {
	ID                 string    `yaml:"id" json:"id"`
	DisplayName        string    `yaml:"displayName" json:"displayName"`
	Family             string    `yaml:"family" json:"family"`
	Default            bool      `yaml:"default" json:"default"`
	ImageURL           string    `yaml:"imageURL" json:"imageURL"`
	ChecksumURL        string    `yaml:"checksumURL" json:"checksumURL"`
	ChecksumFileName   string    `yaml:"checksumFileName" json:"checksumFileName"`
	ImageFileName      string    `yaml:"imageFileName" json:"imageFileName"`
	Compressed         bool      `yaml:"compressed" json:"compressed"`
	PartitionTable     string    `yaml:"partitionTable" json:"partitionTable"`
	ForbidVirtResize   bool      `yaml:"forbidVirtResize" json:"forbidVirtResize"`
	ForbidPad10GiB     bool      `yaml:"forbidPad10GiB" json:"forbidPad10GiB"`
	NativeSizeMinGiB   float64   `yaml:"nativeSizeMinGiB" json:"nativeSizeMinGiB"`
	NativeSizeMaxGiB   float64   `yaml:"nativeSizeMaxGiB" json:"nativeSizeMaxGiB"`
	ExpectedPartitions []int     `yaml:"expectedPartitions" json:"expectedPartitions"`
	RootPartition      int       `yaml:"rootPartition" json:"rootPartition"`
	BootPartition      int       `yaml:"bootPartition" json:"bootPartition"`
	EFIPartition       int       `yaml:"efiPartition" json:"efiPartition"`
	BIOSBootPartition  int       `yaml:"biosBootPartition" json:"biosBootPartition"`
	RootLabel          string    `yaml:"rootLabel" json:"rootLabel"`
	BootLabel          string    `yaml:"bootLabel" json:"bootLabel"`
	EFILabel           string    `yaml:"efiLabel" json:"efiLabel"`
	GrowGiB            int       `yaml:"growGiB" json:"growGiB"`
	FSType             string    `yaml:"fsType" json:"fsType"`
	Reclaim            string    `yaml:"reclaim" json:"reclaim"`
	MinDisk            int       `yaml:"minDisk" json:"minDisk"`
	MinRAM             int       `yaml:"minRam" json:"minRam"`
	SELinuxRelabel     bool      `yaml:"selinuxRelabel" json:"selinuxRelabel"`
	DracutHostonlyFix  bool      `yaml:"dracutHostonlyFix" json:"dracutHostonlyFix"`
	BindGuestCmdline   bool      `yaml:"bindGuestCmdline" json:"bindGuestCmdline"`
	InstallHostname    bool      `yaml:"installHostname" json:"installHostname"`
	LockRootPassword   bool      `yaml:"lockRootPassword" json:"lockRootPassword"`
	KernelMarker       string    `yaml:"kernelMarker" json:"kernelMarker"`
	GlanceNameHint     string    `yaml:"glanceNameHint" json:"glanceNameHint"`
	DescriptionHint    string    `yaml:"descriptionHint" json:"descriptionHint"`
	RequiredBinaries   []string  `yaml:"requiredBinaries" json:"requiredBinaries"`
	Notes              []string  `yaml:"notes" json:"notes"`
	Variants           []Variant `yaml:"variants" json:"variants,omitempty"`
}

func (p Profile) Validate() error {
	if strings.TrimSpace(p.ID) == "" {
		return fmt.Errorf("profile id is required")
	}
	if strings.TrimSpace(p.DisplayName) == "" {
		return fmt.Errorf("profile %s: displayName is required", p.ID)
	}
	switch p.Family {
	case "ubuntu", "rocky", "openeuler":
	default:
		return fmt.Errorf("profile %s: unsupported family %q", p.ID, p.Family)
	}
	if p.ImageURL == "" && p.ImageFileName == "" {
		return fmt.Errorf("profile %s: imageURL or imageFileName is required", p.ID)
	}
	if p.PartitionTable != "gpt" && p.PartitionTable != "mbr" {
		return fmt.Errorf("profile %s: partitionTable must be gpt or mbr", p.ID)
	}
	if p.RootPartition <= 0 {
		return fmt.Errorf("profile %s: rootPartition must be > 0", p.ID)
	}
	if p.MinDisk <= 0 || p.MinRAM <= 0 {
		return fmt.Errorf("profile %s: minDisk and minRam must be > 0", p.ID)
	}
	if p.Reclaim != "zerofree" && p.Reclaim != "fstrim" {
		return fmt.Errorf("profile %s: reclaim must be zerofree or fstrim", p.ID)
	}
	if p.ID == "ubuntu-24.04" {
		if !p.ForbidVirtResize || !p.ForbidPad10GiB {
			return fmt.Errorf("ubuntu-24.04 must forbid virt-resize and 10 GiB padding")
		}
		if p.NativeSizeMinGiB < 1 || p.NativeSizeMaxGiB != 10 {
			return fmt.Errorf("ubuntu-24.04 virtual size window must be [1, 10) GiB")
		}
		want := []int{1, 14, 15, 16}
		if !sameInts(p.ExpectedPartitions, want) {
			return fmt.Errorf("ubuntu-24.04 expectedPartitions must be 1,14,15,16")
		}
	}
	if p.ID == "ubuntu-26.04" && p.GrowGiB != 2 {
		return fmt.Errorf("ubuntu-26.04 must grow +2 GiB")
	}
	if p.ID == "rocky-10.3" {
		if !p.SELinuxRelabel {
			return fmt.Errorf("rocky-10.3 must enable selinux relabel")
		}
		if p.PartitionTable != "gpt" || p.FSType != "xfs" {
			return fmt.Errorf("rocky-10.3 must be GPT with xfs root")
		}
	}
	if p.ID == "openeuler-24.03-lts-sp4" {
		if p.PartitionTable != "mbr" {
			return fmt.Errorf("openeuler must use MBR")
		}
		if !p.DracutHostonlyFix || !p.BindGuestCmdline || !p.InstallHostname {
			return fmt.Errorf("openeuler must enable dracut hostonly fix, guest cmdline bind, and hostname install")
		}
	}
	return nil
}

func sameInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	aa := append([]int(nil), a...)
	bb := append([]int(nil), b...)
	sort.Ints(aa)
	sort.Ints(bb)
	for i := range aa {
		if aa[i] != bb[i] {
			return false
		}
	}
	return true
}

func LoadEmbedded() ([]Profile, error) {
	return loadFS(embedded, "data")
}

func LoadDir(dir string) ([]Profile, error) {
	return loadFS(os.DirFS(dir), ".")
}

func loadFS(fsys fs.FS, root string) ([]Profile, error) {
	var profiles []Profile
	err := fs.WalkDir(fsys, root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".yaml") && !strings.HasSuffix(path, ".yml") {
			return nil
		}
		raw, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		var p Profile
		if err := yaml.Unmarshal(raw, &p); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := p.Validate(); err != nil {
			return err
		}
		profiles = append(profiles, p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(profiles, func(i, j int) bool {
		if profiles[i].Default != profiles[j].Default {
			return profiles[i].Default
		}
		return profiles[i].ID < profiles[j].ID
	})
	if len(profiles) == 0 {
		return nil, fmt.Errorf("no profiles found")
	}
	return profiles, nil
}

func ByID(profiles []Profile, id string) (Profile, error) {
	for _, p := range profiles {
		if p.ID == id {
			return p, nil
		}
	}
	return Profile{}, fmt.Errorf("unknown profile %q", id)
}

func Default(profiles []Profile) Profile {
	for _, p := range profiles {
		if p.Default {
			return p
		}
	}
	return profiles[0]
}

func CopyProfilesFromRepo(dst string) error {
	src := "profiles"
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		in, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), in, 0o644); err != nil {
			return err
		}
	}
	return nil
}
