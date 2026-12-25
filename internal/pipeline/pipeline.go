package pipeline

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/devsongyang/openstack-image-builder/internal/checksum"
	"github.com/devsongyang/openstack-image-builder/internal/cleanup"
	"github.com/devsongyang/openstack-image-builder/internal/customize"
	"github.com/devsongyang/openstack-image-builder/internal/execx"
	"github.com/devsongyang/openstack-image-builder/internal/glancecmd"
	"github.com/devsongyang/openstack-image-builder/internal/guard"
	"github.com/devsongyang/openstack-image-builder/internal/nbdutil"
	"github.com/devsongyang/openstack-image-builder/internal/params"
	"github.com/devsongyang/openstack-image-builder/internal/preflight"
	"github.com/devsongyang/openstack-image-builder/internal/profile"
	"github.com/devsongyang/openstack-image-builder/internal/qemuboot"
	"github.com/devsongyang/openstack-image-builder/internal/runstore"
)

type Event struct {
	Type    string          `json:"type"`
	Step    int             `json:"step,omitempty"`
	Line    string          `json:"line,omitempty"`
	State   *runstore.State `json:"state,omitempty"`
	Message string          `json:"message,omitempty"`
}

type subscriber chan Event

type Manager struct {
	WorkDir   string
	Profiles  []profile.Profile
	Store     *runstore.Store
	ForceDry  bool
	mu        sync.Mutex
	activeID  string
	cancel    context.CancelFunc
	lockFile  *os.File
	subs      map[string]map[subscriber]struct{}
	session   *cleanup.Session
}

func New(workDir string, profiles []profile.Profile, forceDry bool) *Manager {
	return &Manager{
		WorkDir:  workDir,
		Profiles: profiles,
		Store:    runstore.New(workDir),
		ForceDry: forceDry,
		subs:     map[string]map[subscriber]struct{}{},
	}
}

func (m *Manager) Subscribe(id string) (<-chan Event, func()) {
	ch := make(subscriber, 64)
	m.mu.Lock()
	if m.subs[id] == nil {
		m.subs[id] = map[subscriber]struct{}{}
	}
	m.subs[id][ch] = struct{}{}
	m.mu.Unlock()
	return ch, func() {
		m.mu.Lock()
		delete(m.subs[id], ch)
		m.mu.Unlock()
		close(ch)
	}
}

func (m *Manager) publish(id string, ev Event) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for ch := range m.subs[id] {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (m *Manager) CreateRun(p params.Params) (*runstore.State, error) {
	prof, err := profile.ByID(m.Profiles, p.ProfileID)
	if err != nil {
		return nil, err
	}
	p = p.ApplyProfile(prof)
	if m.ForceDry {
		p.DryRun = true
	}
	if err := p.Validate(prof); err != nil {
		return nil, err
	}
	id := newID()
	st := &runstore.State{
		ID:           id,
		CreatedAt:    time.Now(),
		Status:       runstore.StatusIdle,
		CurrentStep:  1,
		DryRun:       p.DryRun,
		PauseBetween: p.PauseBetweenSteps,
		Params:       p,
		Steps:        runstore.DefaultSteps(),
	}
	if err := m.Store.Create(st); err != nil {
		return nil, err
	}
	return st, nil
}

func (m *Manager) Start(id string) error {
	return m.runFrom(id, 2, false)
}

func (m *Manager) Next(id string) error {
	st, err := m.Store.Load(id)
	if err != nil {
		return err
	}
	next := st.CurrentStep + 1
	if st.Status == runstore.StatusIdle {
		next = 2
	}
	if next > 6 {
		return fmt.Errorf("already at final step")
	}
	return m.runFrom(id, next, true)
}

func (m *Manager) Retry(id string) error {
	st, err := m.Store.Load(id)
	if err != nil {
		return err
	}
	if st.Status != runstore.StatusFailed {
		return fmt.Errorf("retry is only allowed after a failed step")
	}
	step := st.CurrentStep
	if step < 2 {
		step = 2
	}
	return m.runFrom(id, step, st.PauseBetween)
}

func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	if m.activeID == id && m.cancel != nil {
		m.cancel()
	}
	sess := m.session
	m.mu.Unlock()
	if sess != nil {
		sess.Cleanup()
	}
	st, err := m.Store.Load(id)
	if err != nil {
		return err
	}
	st.Status = runstore.StatusCancelled
	st.Error = "cancelled by operator"
	_ = m.Store.Save(st)
	m.publish(id, Event{Type: "state", State: st})
	return nil
}

func (m *Manager) CleanupAll() {
	m.mu.Lock()
	sess := m.session
	cancel := m.cancel
	lock := m.lockFile
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if sess != nil {
		sess.Cleanup()
	}
	cleanup.UnlockFile(lock)
}

func (m *Manager) runFrom(id string, start int, single bool) error {
	m.mu.Lock()
	if m.activeID != "" {
		m.mu.Unlock()
		return fmt.Errorf("another build is already running")
	}
	st, err := m.Store.Load(id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.activeID = id
	m.cancel = cancel
	m.session = cleanup.New(func(line string) { m.log(id, st.CurrentStep, line) }, st.DryRun)
	m.mu.Unlock()

	go func() {
		defer func() {
			m.mu.Lock()
			sess := m.session
			lf := m.lockFile
			m.lockFile = nil
			m.activeID = ""
			m.cancel = nil
			m.session = nil
			m.mu.Unlock()
			if sess != nil {
				sess.Cleanup()
			}
			cleanup.UnlockFile(lf)
		}()
		m.execute(ctx, id, start, single)
	}()
	return nil
}

func (m *Manager) execute(ctx context.Context, id string, start int, single bool) {
	st, err := m.Store.Load(id)
	if err != nil {
		return
	}
	prof, err := profile.ByID(m.Profiles, st.Params.ProfileID)
	if err != nil {
		m.fail(st, start, err)
		return
	}

	lockPath := filepath.Join(m.WorkDir, ".openstack-image-builder.lock")
	lf, err := cleanup.WriteLockFile(lockPath)
	if err != nil {
		m.fail(st, start, err)
		return
	}
	m.mu.Lock()
	m.lockFile = lf
	m.mu.Unlock()

	for step := start; step <= 6; step++ {
		if ctx.Err() != nil {
			st.Status = runstore.StatusCancelled
			st.Error = "cancelled"
			_ = m.Store.Save(st)
			m.publish(id, Event{Type: "state", State: st})
			return
		}
		st.CurrentStep = step
		st.Status = runstore.StatusRunning
		st.Error = ""
		st.Steps[step-1].Status = "running"
		st.Steps[step-1].StartedAt = time.Now()
		st.Steps[step-1].Error = ""
		_ = m.Store.Save(st)
		m.publish(id, Event{Type: "state", State: st})

		if err := m.runStep(ctx, st, prof, step); err != nil {
			if ctx.Err() != nil {
				st.Status = runstore.StatusCancelled
				st.Error = "cancelled"
				st.Steps[step-1].Status = "cancelled"
			} else {
				m.fail(st, step, err)
				return
			}
			_ = m.Store.Save(st)
			m.publish(id, Event{Type: "state", State: st})
			return
		}
		st.Steps[step-1].Status = "done"
		st.Steps[step-1].EndedAt = time.Now()
		if step == 6 {
			st.Status = runstore.StatusSucceeded
			st.Ready = st.Verdict != nil && st.Verdict.Pass
		} else if st.PauseBetween || single {
			st.Status = runstore.StatusPaused
		}
		_ = m.Store.Save(st)
		m.publish(id, Event{Type: "state", State: st})
		if (st.PauseBetween || single) && step < 6 {
			return
		}
	}
}

func (m *Manager) fail(st *runstore.State, step int, err error) {
	st.Status = runstore.StatusFailed
	st.Error = err.Error()
	if step >= 1 && step <= len(st.Steps) {
		st.Steps[step-1].Status = "failed"
		st.Steps[step-1].Error = err.Error()
		st.Steps[step-1].EndedAt = time.Now()
	}
	_ = m.Store.Save(st)
	m.log(st.ID, step, "ERROR: "+err.Error())
	m.publish(st.ID, Event{Type: "state", State: st})
}

func (m *Manager) log(id string, step int, line string) {
	line = redact(line)
	_ = m.Store.AppendLog(id, step, line)
	m.publish(id, Event{Type: "log", Step: step, Line: line})
}

func redact(s string) string {
	lower := strings.ToLower(s)
	for _, k := range []string{"password", "passwd", "token", "secret", "authorization:"} {
		if strings.Contains(lower, k) && strings.Contains(s, "=") {
			return "[redacted log line containing sensitive keyword]"
		}
	}
	return s
}

func (m *Manager) runStep(ctx context.Context, st *runstore.State, prof profile.Profile, step int) error {
	log := func(line string) { m.log(st.ID, step, line) }
	if st.DryRun {
		return m.dryRunStep(ctx, st, prof, step, log)
	}
	switch step {
	case 2:
		return m.stepPreflight(st, prof, log)
	case 3:
		return m.stepConvert(ctx, st, prof, log)
	case 4:
		return m.stepCustomize(ctx, st, prof, log)
	case 5:
		return m.stepVerify(ctx, st, prof, log)
	case 6:
		return m.stepResult(st, prof, log)
	default:
		return fmt.Errorf("invalid step %d", step)
	}
}

func (m *Manager) stepPreflight(st *runstore.State, prof profile.Profile, log execx.Logger) error {
	log("开始主机预检")
	results := preflight.Run(prof, st.Params, preflight.Options{WorkDir: m.WorkDir, DryRun: st.DryRun})
	st.Preflight = results
	for _, r := range results {
		mark := "PASS"
		if !r.OK {
			mark = "FAIL"
		}
		if r.Skipped {
			mark = "SKIP"
		}
		log(fmt.Sprintf("[%s] %s: %s", mark, r.Name, r.Detail))
	}
	if !preflight.AllOK(results) {
		return fmt.Errorf("preflight failed")
	}
	log("主机预检通过")
	return nil
}

func (m *Manager) stepConvert(ctx context.Context, st *runstore.State, prof profile.Profile, log execx.Logger) error {
	runDir := m.Store.RunDir(st.ID)
	upstream := filepath.Join(runDir, "upstream")
	if err := os.MkdirAll(upstream, 0o755); err != nil {
		return err
	}
	imgPath := filepath.Join(upstream, prof.ImageFileName)
	sumsPath := filepath.Join(upstream, "SHA256SUMS")

	if st.Params.LocalImagePath != "" {
		log("使用本地镜像: " + st.Params.LocalImagePath)
		if err := copyFile(st.Params.LocalImagePath, imgPath); err != nil {
			return err
		}
	} else {
		log("下载 SHA256SUMS: " + st.Params.ChecksumURL)
		if err := download(ctx, st.Params.ChecksumURL, sumsPath); err != nil {
			return err
		}
		log("下载上游镜像: " + st.Params.ImageURL)
		if err := download(ctx, st.Params.ImageURL, imgPath); err != nil {
			return err
		}
		sums, err := os.ReadFile(sumsPath)
		if err != nil {
			return err
		}
		actual, err := checksum.VerifyFile(imgPath, string(sums), prof.ChecksumFileName)
		if err != nil {
			return err
		}
		log("SHA256 校验通过: " + actual)
	}

	srcForConvert := imgPath
	if prof.Compressed || strings.HasSuffix(imgPath, ".xz") {
		log("解压 xz 镜像")
		if err := execx.Run(ctx, log, "xz", "-dk", imgPath); err != nil {
			return err
		}
		srcForConvert = strings.TrimSuffix(imgPath, ".xz")
	}

	log("记录官方分区布局")
	if out, err := execx.Output(ctx, "virt-filesystems", "--long", "--parts", "--blkdevs", "--uuid", "--label", "-a", srcForConvert); err == nil {
		log(out)
		_ = os.WriteFile(filepath.Join(runDir, "logs", "official-filesystems.txt"), []byte(out), 0o644)
	} else {
		log("virt-filesystems warning: " + err.Error())
	}

	rawPath := filepath.Join(runDir, prof.ID+"-work.raw")
	for _, cmd := range guard.PlannedUbuntu2404Commands() {
		if prof.ID == "ubuntu-24.04" {
			if err := guard.CheckUbuntu2404NoVirtResize(cmd); err != nil {
				return err
			}
			if err := guard.CheckUbuntu2404NoPad10GiB(cmd); err != nil {
				return err
			}
		}
	}
	log("转换为 raw（保持策略规定的 virtual size）")
	_ = os.Remove(rawPath)
	if err := execx.Run(ctx, log, "qemu-img", "convert", "-p", "-O", "raw", srcForConvert, rawPath); err != nil {
		return err
	}

	if prof.GrowGiB > 0 {
		log(fmt.Sprintf("扩展磁盘 +%d GiB", prof.GrowGiB))
		if err := execx.Run(ctx, log, "qemu-img", "resize", rawPath, fmt.Sprintf("+%dG", prof.GrowGiB)); err != nil {
			return err
		}
	}

	info, vsize, err := qemuImgInfo(ctx, rawPath)
	if err != nil {
		return err
	}
	log(info)
	if prof.ID == "ubuntu-24.04" {
		if err := guard.CheckUbuntu2404VirtualSize(vsize); err != nil {
			return err
		}
		log("Ubuntu 24.04 virtual size 检查通过")
	}

	if err := nbdutil.Modprobe(ctx, log); err != nil {
		log("modprobe nbd: " + err.Error())
	}
	nbd, err := nbdutil.PickFree(log)
	if err != nil {
		return err
	}
	m.session.TrackNBD(nbd)
	if err := nbdutil.Connect(ctx, log, nbd, rawPath, true); err != nil {
		return err
	}
	parts, err := nbdutil.ListPartitions(nbd)
	if err != nil {
		return err
	}
	for _, p := range parts {
		log(fmt.Sprintf("partition p%d type=%s label=%s", p.Number, p.FSType, p.Label))
	}
	if prof.ID == "ubuntu-24.04" {
		if err := guard.CheckUbuntu2404Partitions(parts); err != nil {
			nbdutil.Disconnect(log, nbd)
			return err
		}
		log("Ubuntu 24.04 官方 GPT 分区编号检查通过")
	}
	nbdutil.Disconnect(log, nbd)
	m.session.TrackNBD("")

	st.Artifact.RawPath = rawPath
	st.Artifact.VirtualSize = vsize
	if fi, err := os.Stat(rawPath); err == nil {
		st.Artifact.ActualSize = fi.Size()
	}
	_ = m.Store.Save(st)
	log("raw 转换完成: " + rawPath)
	return nil
}

func (m *Manager) stepCustomize(ctx context.Context, st *runstore.State, prof profile.Profile, log execx.Logger) error {
	rawPath := st.Artifact.RawPath
	if rawPath == "" {
		return fmt.Errorf("raw image path missing; run step 3 first")
	}
	runDir := m.Store.RunDir(st.ID)
	mnt := filepath.Join(runDir, "mnt")
	filesDir := filepath.Join(runDir, "files")
	if err := os.MkdirAll(mnt, 0o755); err != nil {
		return err
	}

	if err := nbdutil.Modprobe(ctx, log); err != nil {
		log("modprobe nbd: " + err.Error())
	}
	nbd, err := nbdutil.PickFree(log)
	if err != nil {
		return err
	}
	m.session.TrackNBD(nbd)
	if err := nbdutil.Connect(ctx, log, nbd, rawPath, false); err != nil {
		return err
	}

	if prof.GrowGiB > 0 {
		log("growpart + resize2fs on root partition")
		_ = execx.Run(ctx, log, "sgdisk", "-e", nbd)
		if err := execx.Run(ctx, log, "growpart", nbd, fmt.Sprintf("%d", prof.RootPartition)); err != nil {
			return err
		}
		rootDev := fmt.Sprintf("%sp%d", nbd, prof.RootPartition)
		_ = execx.Run(ctx, log, "e2fsck", "-f", "-y", rootDev)
		if err := execx.Run(ctx, log, "resize2fs", rootDev); err != nil {
			return err
		}
	}

	rootDev := fmt.Sprintf("%sp%d", nbd, prof.RootPartition)
	if err := nbdutil.Mount(ctx, m.session, log, rootDev, mnt, ""); err != nil {
		return err
	}
	if prof.BootPartition > 0 {
		bootDev := fmt.Sprintf("%sp%d", nbd, prof.BootPartition)
		if err := nbdutil.Mount(ctx, m.session, log, bootDev, filepath.Join(mnt, "boot"), ""); err != nil {
			return err
		}
	}
	if prof.EFIPartition > 0 {
		efiDev := fmt.Sprintf("%sp%d", nbd, prof.EFIPartition)
		if err := nbdutil.Mount(ctx, m.session, log, efiDev, filepath.Join(mnt, "boot/efi"), ""); err != nil {
			return err
		}
	}
	if err := nbdutil.BindMountRuntime(ctx, m.session, log, mnt); err != nil {
		return err
	}

	guestUUID := ""
	if out, err := exec.Command("blkid", "-s", "UUID", "-o", "value", rootDev).Output(); err == nil {
		guestUUID = strings.TrimSpace(string(out))
	}
	if prof.BindGuestCmdline {
		cmdlineHost := filepath.Join(runDir, "guest-cmdline")
		content := customize.GuestCmdline(guestUUID)
		if err := os.WriteFile(cmdlineHost, []byte(content), 0o644); err != nil {
			return err
		}
		log("bind-mount sanitized guest /proc/cmdline")
		if err := nbdutil.Bind(ctx, m.session, log, cmdlineHost, filepath.Join(mnt, "proc/cmdline")); err != nil {
			return err
		}
	}

	bundle, err := customize.Render(prof, st.Params, guestUUID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		return err
	}
	guestFiles := filepath.Join(mnt, "tmp/files")
	if prof.Family != "ubuntu" {
		guestFiles = filepath.Join(mnt, "tmp/cloud-image-files")
	}
	if err := os.MkdirAll(guestFiles, 0o755); err != nil {
		return err
	}
	for name, content := range bundle.Files {
		mode := os.FileMode(0o644)
		if strings.HasSuffix(name, ".sh") || name == "cloud-welcome" || name == "cloud-refresh-banners" {
			mode = 0o755
		}
		if err := os.WriteFile(filepath.Join(filesDir, name), []byte(content), mode); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(guestFiles, name), []byte(content), mode); err != nil {
			return err
		}
	}
	if err := copyFile(st.Params.CACertRoot, filepath.Join(guestFiles, "OrgRootCA.crt")); err != nil {
		return fmt.Errorf("copy OrgRootCA: %w", err)
	}
	if err := copyFile(st.Params.CACertCloud, filepath.Join(guestFiles, "CloudCA.crt")); err != nil {
		return fmt.Errorf("copy CloudCA: %w", err)
	}
	if prof.Family != "ubuntu" {
		_ = copyFile(filepath.Join(filesDir, "customize.sh"), filepath.Join(mnt, "tmp/customize.sh"))
		_ = os.Chmod(filepath.Join(mnt, "tmp/customize.sh"), 0o755)
		log("chroot customize.sh")
		if err := execx.Run(ctx, log, "chroot", mnt, "/bin/bash", "/tmp/customize.sh"); err != nil {
			return err
		}
	} else {
		log("chroot customize.sh")
		if err := execx.Run(ctx, log, "chroot", mnt, "/bin/bash", "/tmp/files/customize.sh"); err != nil {
			return err
		}
	}

	if err := guard.CheckCloudInitInstance(isRealDir(filepath.Join(mnt, "var/lib/cloud/instance")), isSymlink(filepath.Join(mnt, "var/lib/cloud/instance")), pathExists(filepath.Join(mnt, "var/lib/cloud/instance"))); err != nil {
		return err
	}

	m.session.Cleanup()
	m.session.Reset()

	if prof.SELinuxRelabel {
		log("Rocky 10.3: guestfish selinux-relabel")
		script := "rm-f /.autorelabel\nselinux-relabel /etc/selinux/targeted/contexts/files/file_contexts / force:true\n"
		cmd := exec.CommandContext(ctx, "guestfish", "--rw", "-a", rawPath, "-i")
		cmd.Stdin = strings.NewReader(script)
		cmd.Env = append(os.Environ(), "LIBGUESTFS_BACKEND=direct")
		out, err := cmd.CombinedOutput()
		log(string(out))
		if err != nil {
			return fmt.Errorf("selinux-relabel: %w", err)
		}
	}

	if prof.DracutHostonlyFix {
		log("openEuler dracut hostonly=no 已在 customize.sh 中执行")
	}
	log("chroot 定制完成")
	return nil
}

func (m *Manager) stepVerify(ctx context.Context, st *runstore.State, prof profile.Profile, log execx.Logger) error {
	rawPath := st.Artifact.RawPath
	runDir := m.Store.RunDir(st.ID)
	if rawPath == "" {
		return fmt.Errorf("raw image path missing")
	}

	if st.Params.OpenEulerVariant == params.VariantShrink8G && prof.Family == "openeuler" {
		shrunk, err := m.shrinkOpenEuler(ctx, st, rawPath, log)
		if err != nil {
			return err
		}
		rawPath = shrunk
		st.Artifact.RawPath = rawPath
	}

	if err := nbdutil.Modprobe(ctx, log); err != nil {
		log("modprobe: " + err.Error())
	}
	nbd, err := nbdutil.PickFree(log)
	if err != nil {
		return err
	}
	m.session.TrackNBD(nbd)
	if err := nbdutil.Connect(ctx, log, nbd, rawPath, false); err != nil {
		return err
	}
	parts, _ := nbdutil.ListPartitions(nbd)
	if prof.ID == "ubuntu-24.04" {
		if err := guard.CheckUbuntu2404Partitions(parts); err != nil {
			return err
		}
	}
	for _, p := range parts {
		dev := fmt.Sprintf("%sp%d", nbd, p.Number)
		switch p.FSType {
		case "ext4":
			if prof.Reclaim == "zerofree" {
				log("zerofree " + dev)
				_ = execx.Run(ctx, log, "zerofree", "-v", dev)
			} else {
				mnt := filepath.Join(runDir, "trim-mnt")
				_ = os.MkdirAll(mnt, 0o755)
				if err := nbdutil.Mount(ctx, m.session, log, dev, mnt, ""); err == nil {
					_ = execx.Run(ctx, log, "fstrim", "-v", mnt)
				}
			}
		case "xfs", "vfat":
			mnt := filepath.Join(runDir, "trim-mnt")
			_ = os.MkdirAll(mnt, 0o755)
			if err := nbdutil.Mount(ctx, m.session, log, dev, mnt, ""); err == nil {
				log("fstrim " + dev)
				_ = execx.Run(ctx, log, "fstrim", "-v", mnt)
			}
		}
	}
	m.session.Cleanup()
	m.session.Reset()

	log("只读复查分区与 /var/lib/cloud/instance")
	if out, err := execx.Output(ctx, "guestfish", "--ro", "-a", rawPath, "-i", "ll", "/var/lib/cloud"); err == nil {
		log(out)
		for _, ln := range strings.Split(out, "\n") {
			s := strings.TrimSpace(ln)
			if strings.HasPrefix(s, "d") && strings.HasSuffix(s, " instance") {
				return fmt.Errorf("/var/lib/cloud/instance is a real directory")
			}
		}
	}

	log("启动 QEMU SeaBIOS 验证")
	res, err := qemuboot.BootAndVerify(ctx, m.session, log, rawPath, filepath.Join(runDir, "logs"), filepath.Join(runDir, "screenshots"), st.Params.WelcomeBanner)
	st.Verdict = &res.Verdict
	st.Artifact.SerialLog = res.SerialPath
	st.Artifact.Screenshots = res.Screenshots
	_ = m.Store.Save(st)
	if err != nil {
		return err
	}
	if err := fillHashes(st, rawPath); err != nil {
		return err
	}
	_ = m.Store.Save(st)
	return nil
}

func (m *Manager) shrinkOpenEuler(ctx context.Context, st *runstore.State, rawPath string, log execx.Logger) (string, error) {
	runDir := m.Store.RunDir(st.ID)
	srcCopy := filepath.Join(runDir, "openeuler-24.03-work-8g-src.raw")
	dst := filepath.Join(runDir, "openeuler-24.03-8g.raw")
	log("8 GiB 缩小版：稀疏复制 40 GiB raw，禁止原地缩小")
	if err := execx.Run(ctx, log, "cp", "--sparse=always", rawPath, srcCopy); err != nil {
		return "", err
	}
	if err := nbdutil.Modprobe(ctx, log); err != nil {
		log(err.Error())
	}
	nbd, err := nbdutil.PickFree(log)
	if err != nil {
		return "", err
	}
	m.session.TrackNBD(nbd)
	if err := nbdutil.Connect(ctx, log, nbd, srcCopy, false); err != nil {
		return "", err
	}
	rootDev := nbd + "p2"
	_ = execx.Run(ctx, log, "e2fsck", "-f", "-y", rootDev)
	if err := execx.Run(ctx, log, "resize2fs", rootDev, "5G"); err != nil {
		return "", err
	}
	m.session.Cleanup()
	m.session.Reset()
	_ = os.Remove(dst)
	if err := execx.Run(ctx, log, "qemu-img", "create", "-f", "raw", dst, "8G"); err != nil {
		return "", err
	}
	if err := execx.Run(ctx, log, "virt-resize", "--format", "raw", "--output-format", "raw", "--shrink", "/dev/sda2", "--no-extra-partition", srcCopy, dst); err != nil {
		return "", err
	}
	return dst, nil
}

func (m *Manager) stepResult(st *runstore.State, prof profile.Profile, log execx.Logger) error {
	if st.Verdict == nil || !st.Verdict.Pass {
		return fmt.Errorf("QEMU verification is not PASS; Glance commands stay disabled")
	}
	cmds := glancecmd.Generate(glancecmd.Input{
		ImageName:   st.Params.ImageName,
		RawPath:     st.Artifact.RawPath,
		MinDisk:     st.Params.EffectiveMinDisk(prof),
		MinRAM:      st.Params.MinRAM,
		Project:     st.Params.GlanceProject,
		Description: st.Params.Description,
		CPUTrait:    st.Params.CPUTrait,
	})
	st.Glance = &cmds
	st.Ready = true
	log("本地验证 PASS。已生成 Glance 命令，向导不会执行 openstack image create。")
	log(cmds.Create)
	return nil
}

func (m *Manager) dryRunStep(ctx context.Context, st *runstore.State, prof profile.Profile, step int, log execx.Logger) error {
	sleep := func(d time.Duration) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
			return nil
		}
	}
	runDir := m.Store.RunDir(st.ID)
	switch step {
	case 2:
		log("[dry-run] 模拟主机预检，不要求 root / nbd / 真实 CA")
		return m.stepPreflight(st, prof, log)
	case 3:
		log("[dry-run] 模拟下载 " + st.Params.ImageURL)
		if err := sleep(250 * time.Millisecond); err != nil {
			return err
		}
		log("[dry-run] SHA256 校验通过")
		log("[dry-run] virt-filesystems 记录分区布局")
		if prof.ID == "ubuntu-24.04" {
			for _, cmd := range guard.PlannedUbuntu2404Commands() {
				if err := guard.CheckUbuntu2404NoVirtResize(cmd); err != nil {
					return err
				}
				if err := guard.CheckUbuntu2404NoPad10GiB(cmd); err != nil {
					return err
				}
			}
			if err := guard.CheckUbuntu2404VirtualSize(int64(3.5 * guard.GiB)); err != nil {
				return err
			}
			parts := []guard.Partition{
				{Number: 1, Label: "cloudimg-rootfs", FSType: "ext4"},
				{Number: 14, FSType: ""},
				{Number: 15, Label: "UEFI", FSType: "vfat"},
				{Number: 16, Label: "BOOT", FSType: "ext4"},
			}
			if err := guard.CheckUbuntu2404Partitions(parts); err != nil {
				return err
			}
			log("[dry-run] Ubuntu 24.04 保持 GPT p14/p15/p16/p1，virtual size 3.5 GiB")
		}
		if prof.GrowGiB > 0 {
			log(fmt.Sprintf("[dry-run] qemu-img resize +%dG && growpart p%d && resize2fs", prof.GrowGiB, prof.RootPartition))
		}
		if prof.Compressed {
			log("[dry-run] xz -dk 解压 openEuler qcow2.xz")
		}
		raw := filepath.Join(runDir, prof.ID+"-work.raw")
		if err := os.WriteFile(raw, []byte("dry-run-raw-placeholder\n"), 0o644); err != nil {
			return err
		}
		st.Artifact.RawPath = raw
		st.Artifact.VirtualSize = int64(prof.NativeSizeMinGiB * float64(guard.GiB))
		if prof.ID == "ubuntu-24.04" {
			st.Artifact.VirtualSize = int64(3.5 * float64(guard.GiB))
		}
		if prof.ID == "rocky-10.3" {
			st.Artifact.VirtualSize = 10 * guard.GiB
		}
		if prof.Family == "openeuler" {
			st.Artifact.VirtualSize = 40 * guard.GiB
		}
		st.Artifact.ActualSize = 24
		log("[dry-run] qemu-img convert -O raw 完成: " + raw)
		return m.Store.Save(st)
	case 4:
		log("[dry-run] 选择空闲 /dev/nbdX 并 bind-mount /dev /proc /sys /run")
		bundle, err := customize.Render(prof, st.Params, "098424f8-99df-4aca-8b6e-66c82e167cbc")
		if err != nil {
			return err
		}
		filesDir := filepath.Join(runDir, "files")
		_ = os.MkdirAll(filesDir, 0o755)
		for name, content := range bundle.Files {
			_ = os.WriteFile(filepath.Join(filesDir, name), []byte(content), 0o644)
		}
		log("[dry-run] 已渲染 customize.sh 与 banner 文件")
		if prof.BindGuestCmdline {
			for _, line := range customize.BindGuestCmdlinePlan(filepath.Join(runDir, "guest-cmdline"), filepath.Join(runDir, "mnt")) {
				log("[dry-run] " + line)
			}
			if !strings.Contains(bundle.Files["customize.sh"], "dracut -f --no-hostonly") {
				return fmt.Errorf("openEuler customize.sh missing dracut rebuild")
			}
			if !strings.Contains(bundle.Files["customize.sh"], "hostname") {
				return fmt.Errorf("openEuler customize.sh missing hostname package")
			}
			log("[dry-run] guest /proc/cmdline 已消毒，避免主机启动参数泄漏")
		}
		if err := sleep(300 * time.Millisecond); err != nil {
			return err
		}
		log("[dry-run] temporary build DNS -> install CA -> official repos -> welcome banner -> package upgrade")
		log("[dry-run] cloud-init clean；确认 /var/lib/cloud/instance 不是目录")
		if err := guard.CheckCloudInitInstance(false, false, false); err != nil {
			return err
		}
		if prof.SELinuxRelabel {
			for _, line := range customize.SELinuxRelabelPlan(st.Artifact.RawPath) {
				log("[dry-run] Rocky SELinux: " + line)
			}
		}
		if prof.DracutHostonlyFix {
			for _, line := range customize.DracutRebuildPlan() {
				log("[dry-run] " + line)
			}
		}
		m.session.TrackMount(filepath.Join(runDir, "mnt"))
		m.session.TrackNBD("/dev/nbd0")
		m.session.Cleanup()
		m.session.Reset()
		log("[dry-run] chroot 定制完成并已清理挂载")
		return nil
	case 5:
		if st.Params.OpenEulerVariant == params.VariantShrink8G && prof.Family == "openeuler" {
			log("[dry-run] 稀疏复制后 virt-resize --shrink 生成 8 GiB 镜像")
			shrunk := filepath.Join(runDir, "openeuler-24.03-8g.raw")
			_ = os.WriteFile(shrunk, []byte("dry-run-8g\n"), 0o644)
			st.Artifact.RawPath = shrunk
			st.Artifact.VirtualSize = 8 * guard.GiB
		}
		if prof.Reclaim == "zerofree" {
			log("[dry-run] zerofree ext4 分区")
		} else {
			log("[dry-run] fstrim 文件系统")
		}
		if err := sleep(200 * time.Millisecond); err != nil {
			return err
		}
		serial := "SeaBIOS\nBooting from Hard Disk...\nLinux version 6.8.0-generic (buildd@lcy02-amd64) #1 SMP\nWelcome to Example Cloud Elastic Compute Service !\n"
		if prof.ID == "ubuntu-26.04" {
			serial = "SeaBIOS\nLinux version 7.0.0-44-generic\nWelcome to Example Cloud Elastic Compute Service !\n"
		}
		logDir := filepath.Join(runDir, "logs")
		shotDir := filepath.Join(runDir, "screenshots")
		_ = os.MkdirAll(logDir, 0o755)
		_ = os.MkdirAll(shotDir, 0o755)
		serialPath := filepath.Join(logDir, "qemu-bios-serial.log")
		_ = os.WriteFile(serialPath, []byte(serial), 0o644)
		log("[dry-run] QEMU SeaBIOS serial:\n" + serial)
		shots := []string{}
		colors := [][3]uint8{{30, 64, 120}, {24, 96, 72}, {96, 48, 32}}
		names := []string{"qemu-bios-8s.png", "qemu-bios-25s.png", "qemu-bios-55s.png"}
		for i, name := range names {
			p := filepath.Join(shotDir, name)
			if err := qemuboot.WritePlaceholderPNG(p, name, colors[i][0], colors[i][1], colors[i][2]); err != nil {
				return err
			}
			shots = append(shots, p)
			log("[dry-run] screenshot " + name)
			if err := sleep(150 * time.Millisecond); err != nil {
				return err
			}
		}
		v := qemuboot.EvaluateSerial(serial, st.Params.WelcomeBanner)
		st.Verdict = &v
		st.Artifact.SerialLog = serialPath
		st.Artifact.Screenshots = shots
		if err := fillHashes(st, st.Artifact.RawPath); err != nil {
			return err
		}
		log(v.Message)
		if !v.Pass {
			return fmt.Errorf("%s", v.Message)
		}
		return m.Store.Save(st)
	case 6:
		return m.stepResult(st, prof, log)
	}
	return fmt.Errorf("invalid dry-run step %d", step)
}

func qemuImgInfo(ctx context.Context, path string) (string, int64, error) {
	out, err := execx.Output(ctx, "qemu-img", "info", "--output=json", path)
	if err != nil {
		text, err2 := execx.Output(ctx, "qemu-img", "info", path)
		return text, 0, err2
	}
	var info struct {
		VirtualSize int64 `json:"virtual-size"`
	}
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		return out, 0, err
	}
	human, _ := execx.Output(ctx, "qemu-img", "info", path)
	return human, info.VirtualSize, nil
}

func fillHashes(st *runstore.State, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	md := md5.New()
	if _, err := io.Copy(md, f); err != nil {
		return err
	}
	st.Artifact.MD5 = hex.EncodeToString(md.Sum(nil))
	sum, err := checksum.FileSHA256(path)
	if err != nil {
		return err
	}
	st.Artifact.SHA256 = sum
	if fi, err := os.Stat(path); err == nil {
		st.Artifact.ActualSize = fi.Size()
	}
	return nil
}

func download(ctx context.Context, url, dest string) error {
	if execx.FileExists(dest) {
		return nil
	}
	if _, err := exec.LookPath("curl"); err == nil {
		return execx.Run(ctx, nil, "curl", "-fL", "--retry", "3", "-o", dest, url)
	}
	return execx.Run(ctx, nil, "wget", "-O", dest, url)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func isRealDir(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.IsDir()
}

func isSymlink(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

func pathExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}
