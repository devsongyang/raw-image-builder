package customize

import (
	"fmt"
	"strings"

	"github.com/devsongyang/openstack-image-builder/internal/params"
	"github.com/devsongyang/openstack-image-builder/internal/profile"
)

type Bundle struct {
	Files map[string]string `json:"files"`
}

func Render(prof profile.Profile, p params.Params, guestRootUUID string) (Bundle, error) {
	p = p.ApplyProfile(prof)
	if err := p.Validate(prof); err != nil {
		return Bundle{}, err
	}
	files := map[string]string{}
	files["cloud-welcome"] = welcomeScript(p.WelcomeBanner)
	files["00-cloud-image.conf"] = sshdDropIn(p.AllowRootPasswordLogin)
	files["99-cloud-image.cfg"] = cloudInitCfg(prof, p)
	switch prof.Family {
	case "ubuntu":
		files["cloud-refresh-banners"] = ubuntuRefresh(p)
		files["cloud-welcome.service"] = ubuntuWelcomeService()
		files["99-cloud-image-issue"] = ubuntuAptHook()
		files["customize.sh"] = ubuntuCustomize(p)
	case "rocky":
		files["cloud-refresh-banners"] = rpmRefresh(p, "Rocky")
		files["cloud-welcome.service"] = rpmWelcomeService()
		files["customize.sh"] = rockyCustomize(p)
	case "openeuler":
		files["cloud-refresh-banners"] = rpmRefresh(p, "openEuler")
		files["cloud-welcome.service"] = rpmWelcomeService()
		files["cloud-image-dracut.conf"] = dracutConf()
		files["guest-cmdline"] = GuestCmdline(guestRootUUID)
		files["customize.sh"] = openEulerCustomize(p, guestRootUUID)
	default:
		return Bundle{}, fmt.Errorf("unsupported family %s", prof.Family)
	}
	return Bundle{Files: files}, nil
}

func GuestCmdline(rootUUID string) string {
	if rootUUID == "" {
		rootUUID = "GUEST_ROOT_UUID"
	}
	return fmt.Sprintf("root=UUID=%s ro console=tty1 console=ttyS0 rootfstype=ext4 quiet oops=panic softlockup_panic=1 nmi_watchdog=1 rd.shell=0 selinux=0 crashkernel=256M panic=3\n", rootUUID)
}

func BindGuestCmdlinePlan(hostCmdlinePath, mountPoint string) []string {
	return []string{
		"write sanitized guest cmdline to " + hostCmdlinePath,
		"mount --bind " + hostCmdlinePath + " " + mountPoint + "/proc/cmdline",
	}
}

func SELinuxRelabelPlan(rawPath string) []string {
	return []string{
		"guestfish --rw -a " + rawPath + " -i",
		"rm-f /.autorelabel",
		"selinux-relabel /etc/selinux/targeted/contexts/files/file_contexts / force:true",
	}
}

func DracutRebuildPlan() []string {
	return []string{
		"install /etc/dracut.conf.d/cloud-image.conf with hostonly=no",
		"dracut -f --no-hostonly",
	}
}

func dnsBlock(servers []string) string {
	var b strings.Builder
	for _, s := range servers {
		fmt.Fprintf(&b, "nameserver %s\n", s)
	}
	b.WriteString("options timeout:2 attempts:3\n")
	return b.String()
}

func welcomeScript(msg string) string {
	return fmt.Sprintf(`#!/bin/sh
# Print the Example Cloud ECS welcome on VGA/VNC (tty1) and serial consoles.
MSG=%s
for dev in /dev/tty1 /dev/ttyS0 /dev/ttyS1 /dev/hvc0; do
    if [ -c "$dev" ] && [ -w "$dev" ]; then
        printf '\n%%s\n\n' "$MSG" >"$dev" 2>/dev/null || true
    fi
done
exit 0
`, shellSingle(msg))
}

func ubuntuRefresh(p params.Params) string {
	msg := p.WelcomeBanner
	if p.MOTDStyle == params.MOTDBannerOnly {
		return fmt.Sprintf(`#!/bin/sh
set -eu
MSG=%s
printf '%%s\n\n\\n \\l\n\n' "$MSG" > /etc/issue
chmod 0644 /etc/issue
mkdir -p /etc/update-motd.d
printf '#!/bin/sh\nprintf '"'"'\\n%%s\\n'"'"' '"'"'%%s'"'"'\n' "$MSG" > /etc/update-motd.d/00-00-cloud-welcome
chmod 0755 /etc/update-motd.d/00-00-cloud-welcome
for s in /etc/update-motd.d/*; do
    [ -e "$s" ] || continue
    base=$(basename -- "$s")
    if [ "$base" = "00-00-cloud-welcome" ]; then
        continue
    fi
    if [ -f "$s" ] || [ -L "$s" ]; then
        chmod a-x "$s" 2>/dev/null || true
    fi
done
exit 0
`, shellSingle(msg))
	}
	return fmt.Sprintf(`#!/bin/sh
# Keep default Ubuntu MOTD and append the cloud welcome banner.
set -eu
MSG=%s
printf '%%s\n\n\\n \\l\n\n' "$MSG" > /etc/issue
chmod 0644 /etc/issue
mkdir -p /etc/update-motd.d
rm -f /etc/update-motd.d/00-00-cloud-welcome
cat > /etc/update-motd.d/99-cloud-welcome << 'END99'
#!/bin/sh
printf "\n%%s\n\n" %s
END99
chmod 0755 /etc/update-motd.d/99-cloud-welcome
exit 0
`, shellSingle(msg), shellQuotePrintf(msg))
}

func rpmRefresh(p params.Params, distro string) string {
	_ = distro
	return fmt.Sprintf(`#!/bin/sh
set -eu
MSG=%s
printf '%%s\n\n\\n \\l\n\n' "$MSG" > /etc/issue
chmod 0644 /etc/issue
mkdir -p /etc/motd.d
cat > /etc/motd.d/99-cloud-welcome << 'END99'
%s

END99
chmod 0644 /etc/motd.d/99-cloud-welcome
exit 0
`, shellSingle(p.WelcomeBanner), p.WelcomeBanner)
}

func ubuntuWelcomeService() string {
	return `[Unit]
Description=Example Cloud Elastic Compute Service welcome banner
Documentation=file:///etc/issue
After=network-online.target systemd-user-sessions.service
Before=getty@tty1.service serial-getty@ttyS0.service getty.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/local/libexec/cloud-welcome

[Install]
WantedBy=multi-user.target
`
}

func rpmWelcomeService() string {
	return `[Unit]
Description=Example Cloud Elastic Compute Service welcome banner
Documentation=file:///etc/issue
After=network-online.target systemd-user-sessions.service
Before=getty@tty1.service serial-getty@ttyS0.service getty.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStartPre=/usr/local/sbin/cloud-refresh-banners
ExecStart=/usr/local/libexec/cloud-welcome

[Install]
WantedBy=multi-user.target
`
}

func ubuntuAptHook() string {
	return `DPkg::Post-Invoke { "[ -x /usr/local/libexec/cloud-refresh-banners ] && /usr/local/libexec/cloud-refresh-banners || true"; };
`
}

func sshdDropIn(allow bool) string {
	if allow {
		return `# Example Cloud ECS: allow root password login.
# First-obtained-value wins in sshd_config; this file is included first.
# No password is baked into the image.
PermitRootLogin yes
PasswordAuthentication yes
`
	}
	return `# Example Cloud ECS: keep root password login disabled.
PermitRootLogin prohibit-password
PasswordAuthentication no
`
}

func cloudInitCfg(prof profile.Profile, p params.Params) string {
	disableRoot := "true"
	sshPw := "false"
	if p.AllowRootPasswordLogin {
		disableRoot = "false"
		sshPw = "true"
	}
	var b strings.Builder
	b.WriteString("# Example Cloud ECS image defaults.\n")
	b.WriteString("# No password is baked into the image; set it later with\n")
	b.WriteString("# `openstack server set --password` (qemu-guest-agent).\n")
	if prof.Family == "ubuntu" {
		b.WriteString("apt:\n  preserve_sources_list: true\n")
	}
	fmt.Fprintf(&b, "disable_root: %s\nssh_pwauth: %s\n", disableRoot, sshPw)
	if prof.Family == "openeuler" {
		b.WriteString("datasource_list: [ OpenStack, ConfigDrive ]\n")
	}
	return b.String()
}

func dracutConf() string {
	return `# Example Cloud: never build a host-only initramfs. This image is customized
# on a physical Ubuntu deploy host; a host-only initramfs would omit
# virtio drivers needed to boot on OpenStack.
hostonly="no"
hostonly_cmdline="no"
add_drivers+=" virtio virtio_ring virtio_pci virtio_blk virtio_scsi virtio_net virtio_console virtio_mmio "
`
}

func ubuntuCustomize(p params.Params) string {
	return fmt.Sprintf(`#!/bin/bash
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
export NEEDRESTART_MODE=a
export APT_LISTCHANGES_FRONTEND=none

SRC=/tmp/files

rm -f /etc/resolv.conf
cat > /etc/resolv.conf << 'DNS'
%sDNS

install -d -m 0755 /usr/local/share/ca-certificates /usr/local/libexec \
    /etc/update-motd.d /etc/cloud/cloud.cfg.d /etc/apt/apt.conf.d \
    /etc/ssh/sshd_config.d

install -m 0644 "$SRC/OrgRootCA.crt" /usr/local/share/ca-certificates/OrgRootCA.crt
install -m 0644 "$SRC/CloudCA.crt" /usr/local/share/ca-certificates/CloudCA.crt
update-ca-certificates

# Keep official Ubuntu apt sources. Do not switch to internal mirror.

install -m 0755 "$SRC/cloud-welcome" /usr/local/libexec/cloud-welcome
install -m 0755 "$SRC/cloud-refresh-banners" /usr/local/libexec/cloud-refresh-banners
install -m 0644 "$SRC/cloud-welcome.service" /etc/systemd/system/cloud-welcome.service
install -m 0644 "$SRC/99-cloud-image.cfg" /etc/cloud/cloud.cfg.d/99-cloud-image.cfg
install -m 0644 "$SRC/99-cloud-image-issue" /etc/apt/apt.conf.d/99-cloud-image-issue
install -m 0644 "$SRC/00-cloud-image.conf" /etc/ssh/sshd_config.d/00-cloud-image.conf

/usr/local/libexec/cloud-refresh-banners
systemctl enable cloud-welcome.service

apt-get update
apt-get -y -o Dpkg::Options::="--force-confold" dist-upgrade
apt-get -y -o Dpkg::Options::="--force-confold" install qemu-guest-agent cloud-init cloud-guest-utils
systemctl enable qemu-guest-agent.service

apt-get -y autoremove --purge
apt-get clean
rm -rf /var/lib/apt/lists/*

if command -v cloud-init >/dev/null 2>&1; then
    cloud-init clean --logs --seed || true
fi
if [ -d /var/lib/cloud/instance ] && [ ! -L /var/lib/cloud/instance ]; then
    rm -rf /var/lib/cloud/instance
fi
mkdir -p /var/lib/cloud/data /var/lib/cloud/handlers /var/lib/cloud/instances \
         /var/lib/cloud/scripts /var/lib/cloud/seed
truncate -s 0 /etc/machine-id
rm -f /var/lib/dbus/machine-id
find /var/log -type f -name '*.gz' -delete || true
find /var/log -type f -exec truncate -s 0 {} + || true
rm -f /root/.bash_history
rm -f /root/image-build-facts.txt

/usr/local/libexec/cloud-refresh-banners
ln -sfn ../run/systemd/resolve/stub-resolv.conf /etc/resolv.conf
echo "customize.sh finished successfully"
`, dnsBlock(p.DNSServers))
}

func rockyCustomize(p params.Params) string {
	lock := ""
	if p.AllowRootPasswordLogin {
		lock = "usermod -p '!' root || true\n"
	} else {
		lock = "usermod -p '!' root || true\n"
	}
	return fmt.Sprintf(`#!/bin/bash
set -euo pipefail
export LC_ALL=C

RESOLV=/etc/resolv.conf
RESOLV_BACKUP=/root/.resolv.conf.build-backup
RESOLV_LINK_BACKUP=/root/.resolv.conf.build-link
rm -f "$RESOLV_BACKUP" "$RESOLV_LINK_BACKUP"
if [ -L "$RESOLV" ]; then
  readlink "$RESOLV" > "$RESOLV_LINK_BACKUP"
  rm -f "$RESOLV"
elif [ -e "$RESOLV" ]; then
  cp -a "$RESOLV" "$RESOLV_BACKUP"
fi
cat > "$RESOLV" << 'DNS'
%sDNS

install -m 0644 /tmp/cloud-image-files/OrgRootCA.crt /etc/pki/ca-trust/source/anchors/OrgRootCA.crt
install -m 0644 /tmp/cloud-image-files/CloudCA.crt /etc/pki/ca-trust/source/anchors/CloudCA.crt
update-ca-trust extract

install -d -m 0755 /usr/local/sbin /usr/local/libexec /etc/ssh/sshd_config.d /etc/cloud/cloud.cfg.d
install -m 0755 /tmp/cloud-image-files/cloud-refresh-banners /usr/local/sbin/cloud-refresh-banners
install -m 0755 /tmp/cloud-image-files/cloud-welcome /usr/local/libexec/cloud-welcome
install -m 0644 /tmp/cloud-image-files/cloud-welcome.service /etc/systemd/system/cloud-welcome.service
install -m 0644 /tmp/cloud-image-files/00-cloud-image.conf /etc/ssh/sshd_config.d/00-cloud-image.conf
install -m 0644 /tmp/cloud-image-files/99-cloud-image.cfg /etc/cloud/cloud.cfg.d/99-cloud-image.cfg
/usr/local/sbin/cloud-refresh-banners

dnf -y upgrade
dnf -y install qemu-guest-agent cloud-init cloud-utils-growpart
if dnf --version 2>&1 | head -20 | grep -qiE 'dnf5|dnf 5'; then
  dnf -y install libdnf5-plugin-actions || dnf -y install dnf5-plugin-actions || true
  mkdir -p /etc/dnf/libdnf5-plugins/actions.d
  cat > /etc/dnf/libdnf5-plugins/actions.d/cloud-image-banners.actions << 'ACT'
post_transaction::::/usr/local/sbin/cloud-refresh-banners
ACT
  chmod 0644 /etc/dnf/libdnf5-plugins/actions.d/cloud-image-banners.actions
else
  dnf -y install python3-dnf-plugin-post-transaction-actions || true
  mkdir -p /etc/dnf/plugins/post-transaction-actions.d
  printf '%%s\n' '*:any:/usr/local/sbin/cloud-refresh-banners' \
    > /etc/dnf/plugins/post-transaction-actions.d/cloud-refresh-banners.action
fi

systemctl enable cloud-welcome.service
systemctl enable qemu-guest-agent.service || systemctl enable qemu-guest-agent || true
systemctl enable cloud-init-local.service cloud-init.service cloud-config.service cloud-final.service || true

%s
cloud-init clean --logs || cloud-init clean || true
if [ -e /var/lib/cloud/instance ] && [ ! -L /var/lib/cloud/instance ]; then
  rm -rf /var/lib/cloud/instance
fi
: > /etc/machine-id
if [ -f /var/lib/dbus/machine-id ]; then
  : > /var/lib/dbus/machine-id
fi
rm -f /etc/ssh/ssh_host_* || true
find /var/log -type f -name '*.log' -exec truncate -s 0 {} \; 2>/dev/null || true
rm -rf /var/cache/dnf/* /var/cache/yum/* /var/tmp/* /tmp/cloud-image-files || true
dnf clean all || true
rm -f /root/.bash_history /root/image-build-facts.txt

rm -f "$RESOLV"
if [ -f "$RESOLV_LINK_BACKUP" ]; then
  ln -s "$(cat "$RESOLV_LINK_BACKUP")" "$RESOLV"
elif [ -f "$RESOLV_BACKUP" ]; then
  mv "$RESOLV_BACKUP" "$RESOLV"
else
  ln -s ../run/NetworkManager/resolv.conf "$RESOLV" || \
    ln -s ../run/systemd/resolve/stub-resolv.conf "$RESOLV" || true
fi
rm -f "$RESOLV_BACKUP" "$RESOLV_LINK_BACKUP"
echo "customize.sh finished successfully"
`, dnsBlock(p.DNSServers), lock)
}

func openEulerCustomize(p params.Params, guestRootUUID string) string {
	if guestRootUUID == "" {
		guestRootUUID = "GUEST_ROOT_UUID"
	}
	return fmt.Sprintf(`#!/bin/bash
set -euo pipefail
export LC_ALL=C
ROOT_UUID=%s
GUEST_CMDLINE="root=UUID=${ROOT_UUID} ro console=tty1 console=ttyS0 rootfstype=ext4 quiet oops=panic softlockup_panic=1 nmi_watchdog=1 rd.shell=0 selinux=0 crashkernel=256M panic=3"

RESOLV=/etc/resolv.conf
RESOLV_BACKUP=/root/.resolv.conf.build-backup
RESOLV_LINK_BACKUP=/root/.resolv.conf.build-link
rm -f "$RESOLV_BACKUP" "$RESOLV_LINK_BACKUP"
if [ -L "$RESOLV" ]; then
  readlink "$RESOLV" > "$RESOLV_LINK_BACKUP"
  rm -f "$RESOLV"
elif [ -e "$RESOLV" ]; then
  cp -a "$RESOLV" "$RESOLV_BACKUP"
fi
cat > "$RESOLV" << 'DNS'
%sDNS

install -d -m 0755 /etc/pki/ca-trust/source/anchors
install -m 0644 /tmp/cloud-image-files/OrgRootCA.crt /etc/pki/ca-trust/source/anchors/OrgRootCA.crt
install -m 0644 /tmp/cloud-image-files/CloudCA.crt /etc/pki/ca-trust/source/anchors/CloudCA.crt
update-ca-trust extract

# Wipe any published default hash. Never write a real password.
usermod -p '!' root

dnf -y upgrade --disablerepo=debuginfo,source,update-source
dnf -y install --disablerepo=debuginfo,source,update-source \
  qemu-guest-agent cloud-init cloud-utils-growpart parted hostname

echo -n "proc cmdline: "; cat /proc/cmdline; echo
if grep -q "${ROOT_UUID}" /proc/cmdline; then
  echo "guest cmdline overlay OK"
else
  echo "ERROR: /proc/cmdline is leaking host values"
  cat /proc/cmdline
  exit 1
fi

if grep -E '^\s*linux(efi)?\s+' /boot/grub2/grub.cfg | grep -vq "root=UUID=${ROOT_UUID}"; then
  grub2-mkconfig -o /boot/grub2/grub.cfg
fi
if ! grep -E '^\s*linux' /boot/grub2/grub.cfg | grep -q "root=UUID=${ROOT_UUID}"; then
  echo "ERROR: grub.cfg does not contain official root UUID"
  exit 1
fi
if ! grep -E '^\s*linux' /boot/grub2/grub.cfg | grep -q "console=ttyS0"; then
  echo "ERROR: grub.cfg missing console=ttyS0"
  exit 1
fi
if [ -f /etc/kernel/cmdline ] && ! grep -q "${ROOT_UUID}" /etc/kernel/cmdline; then
  printf '%%s\n' "$GUEST_CMDLINE" > /etc/kernel/cmdline
fi

if [ -x /usr/sbin/security-tool.sh ] && [ -f /etc/openEuler_security/security ]; then
  if grep -q '^OPENEULER_SECURITY=0' /etc/openEuler_security/security; then
    /usr/sbin/security-tool.sh -d / -c /etc/openEuler_security/security.conf \
      -u /etc/openEuler_security/usr-security.conf \
      -l /var/log/openEuler-security.build.log -s || true
  fi
  systemctl disable openEuler-security.service || true
fi

install -d -m 0755 /usr/local/sbin /usr/local/libexec /etc/ssh/sshd_config.d /etc/cloud/cloud.cfg.d /etc/dracut.conf.d
install -m 0755 /tmp/cloud-image-files/cloud-refresh-banners /usr/local/sbin/cloud-refresh-banners
install -m 0755 /tmp/cloud-image-files/cloud-welcome /usr/local/libexec/cloud-welcome
install -m 0644 /tmp/cloud-image-files/cloud-welcome.service /etc/systemd/system/cloud-welcome.service
install -m 0644 /tmp/cloud-image-files/00-cloud-image.conf /etc/ssh/sshd_config.d/00-cloud-image.conf
install -m 0644 /tmp/cloud-image-files/99-cloud-image.cfg /etc/cloud/cloud.cfg.d/99-cloud-image.cfg
install -m 0644 /tmp/cloud-image-files/cloud-image-dracut.conf /etc/dracut.conf.d/cloud-image.conf
/usr/local/sbin/cloud-refresh-banners

if dnf --version 2>&1 | sed -n '1,20p' | grep -qiE 'dnf5|dnf 5'; then
  dnf -y install --disablerepo=debuginfo,source,update-source libdnf5-plugin-actions \
    || dnf -y install --disablerepo=debuginfo,source,update-source dnf5-plugin-actions || true
  mkdir -p /etc/dnf/libdnf5-plugins/actions.d
  cat > /etc/dnf/libdnf5-plugins/actions.d/cloud-image-banners.actions << 'ACT'
post_transaction::::/usr/local/sbin/cloud-refresh-banners
ACT
else
  dnf -y install --disablerepo=debuginfo,source,update-source python3-dnf-plugin-post-transaction-actions || true
  mkdir -p /etc/dnf/plugins/post-transaction-actions.d
  printf '%%s\n' '*:any:/usr/local/sbin/cloud-refresh-banners' \
    > /etc/dnf/plugins/post-transaction-actions.d/cloud-refresh-banners.action
fi

systemctl enable cloud-welcome.service
systemctl enable qemu-guest-agent.service || true
systemctl enable cloud-init-local.service cloud-init.service cloud-config.service cloud-final.service || true
systemctl disable openEuler-security.service || true

# Rebuild initramfs with virtio drivers; host-only initramfs cannot boot on OpenStack.
dracut -f --no-hostonly

usermod -p '!' root
cloud-init clean --logs || cloud-init clean || true
if [ -e /var/lib/cloud/instance ] && [ ! -L /var/lib/cloud/instance ]; then
  rm -rf /var/lib/cloud/instance
fi
: > /etc/machine-id
rm -f /var/lib/dbus/machine-id
rm -f /etc/ssh/ssh_host_* || true
find /root -maxdepth 2 -name 'authorized_keys' -delete 2>/dev/null || true
find /var/log -type f -name '*.log' -exec truncate -s 0 {} \; 2>/dev/null || true
rm -rf /var/cache/dnf/* /var/cache/yum/* /var/tmp/* /tmp/cloud-image-files || true
dnf clean all || true
rm -f /root/.bash_history /root/image-build-facts.txt

rm -f "$RESOLV"
if [ -f "$RESOLV_LINK_BACKUP" ]; then
  ln -s "$(cat "$RESOLV_LINK_BACKUP")" "$RESOLV"
elif [ -f "$RESOLV_BACKUP" ]; then
  mv "$RESOLV_BACKUP" "$RESOLV"
fi
rm -f "$RESOLV_BACKUP" "$RESOLV_LINK_BACKUP"
echo "customize.sh finished successfully"
`, shellSingle(guestRootUUID), dnsBlock(p.DNSServers))
}

func shellSingle(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

func shellQuotePrintf(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}
