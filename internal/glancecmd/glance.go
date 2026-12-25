package glancecmd

import (
	"fmt"
	"strings"
)

type Input struct {
	ImageName   string
	RawPath     string
	MinDisk     int
	MinRAM      int
	Project     string
	Description string
	CPUTrait    string
}

type Commands struct {
	LoadEnv     string `json:"loadEnv"`
	Create      string `json:"create"`
	ProtectHint string `json:"protectHint"`
	Protect     string `json:"protect"`
}

func Generate(in Input) Commands {
	if in.MinRAM == 0 {
		in.MinRAM = 1024
	}
	if in.Project == "" {
		in.Project = "images"
	}
	var b strings.Builder
	b.WriteString("source /opt/openstack-admin/bin/activate\n")
	b.WriteString("source /etc/openstack/admin-openrc.sh\n")
	b.WriteString("unset OS_PROJECT_NAME\n")
	b.WriteString("# Replace <IMAGES_PROJECT_ID> with the target Glance project ID before running.\n")
	b.WriteString("export OS_PROJECT_ID=<IMAGES_PROJECT_ID>\n")

	var c strings.Builder
	c.WriteString("openstack image create ")
	c.WriteString(shellQuote(in.ImageName))
	c.WriteString(" \\\n")
	c.WriteString("  --file ")
	c.WriteString(shellQuote(in.RawPath))
	c.WriteString(" \\\n")
	c.WriteString("  --disk-format raw --container-format bare \\\n")
	fmt.Fprintf(&c, "  --min-disk %d --min-ram %d \\\n", in.MinDisk, in.MinRAM)
	c.WriteString("  --property hw_disk_bus=virtio \\\n")
	c.WriteString("  --property hw_scsi_model=virtio-scsi \\\n")
	c.WriteString("  --property hw_qemu_guest_agent=yes \\\n")
	c.WriteString("  --property os_type=linux \\\n")
	c.WriteString("  --property os_admin_user=root \\\n")
	c.WriteString("  --property description=")
	c.WriteString(shellQuote(in.Description))
	c.WriteString(" \\\n")
	if trait := strings.TrimSpace(in.CPUTrait); trait != "" {
		c.WriteString("  --property ")
		c.WriteString(shellQuote(trait))
		c.WriteString(" \\\n")
	}
	c.WriteString("  --shared --project ")
	c.WriteString(in.Project)

	return Commands{
		LoadEnv:     b.String(),
		Create:      c.String(),
		ProtectHint: "仅在测试虚拟机启动成功后再执行 protected。将 <IMAGE_ID> 替换为上一步返回的镜像 ID。",
		Protect:     "openstack image set --protected <IMAGE_ID>",
	}
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	if strings.ContainsAny(s, " \t\n'\"\\$`!()<>|&;") {
		return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
	}
	return s
}
