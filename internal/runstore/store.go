package runstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/devsongyang/openstack-image-builder/internal/glancecmd"
	"github.com/devsongyang/openstack-image-builder/internal/params"
	"github.com/devsongyang/openstack-image-builder/internal/qemuboot"
)

const (
	StatusIdle      = "idle"
	StatusRunning   = "running"
	StatusPaused    = "paused"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
	StatusSucceeded = "succeeded"
)

type StepState struct {
	Index     int       `json:"index"`
	Key       string    `json:"key"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	StartedAt time.Time `json:"startedAt,omitempty"`
	EndedAt   time.Time `json:"endedAt,omitempty"`
	Error     string    `json:"error,omitempty"`
}

type Artifact struct {
	RawPath      string `json:"rawPath,omitempty"`
	VirtualSize  int64  `json:"virtualSize,omitempty"`
	ActualSize   int64  `json:"actualSize,omitempty"`
	MD5          string `json:"md5,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	Kernel       string `json:"kernel,omitempty"`
	SerialLog    string `json:"serialLog,omitempty"`
	Screenshots  []string `json:"screenshots,omitempty"`
}

type State struct {
	ID            string             `json:"id"`
	CreatedAt     time.Time          `json:"createdAt"`
	UpdatedAt     time.Time          `json:"updatedAt"`
	Status        string             `json:"status"`
	CurrentStep   int                `json:"currentStep"`
	DryRun        bool               `json:"dryRun"`
	PauseBetween  bool               `json:"pauseBetween"`
	Params        params.Params      `json:"params"`
	Steps         []StepState        `json:"steps"`
	Preflight     []CheckResult      `json:"preflight,omitempty"`
	Verdict       *qemuboot.Verdict  `json:"verdict,omitempty"`
	Artifact      Artifact           `json:"artifact"`
	Glance        *glancecmd.Commands `json:"glance,omitempty"`
	Ready         bool               `json:"ready"`
	Error         string             `json:"error,omitempty"`
}

type CheckResult struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Detail  string `json:"detail"`
	Skipped bool   `json:"skipped,omitempty"`
}

type Store struct {
	root string
	mu   sync.Mutex
}

func New(root string) *Store {
	return &Store{root: root}
}

func (s *Store) Root() string { return s.root }

func (s *Store) RunDir(id string) string {
	return filepath.Join(s.root, "runs", id)
}

func DefaultSteps() []StepState {
	return []StepState{
		{Index: 1, Key: "config", Title: "配置 Profile 与参数", Status: "done"},
		{Index: 2, Key: "preflight", Title: "主机预检", Status: "pending"},
		{Index: 3, Key: "convert", Title: "下载、SHA256 校验与 raw 转换", Status: "pending"},
		{Index: 4, Key: "customize", Title: "chroot 定制", Status: "pending"},
		{Index: 5, Key: "verify", Title: "收缩/清零与 QEMU SeaBIOS 验证", Status: "pending"},
		{Index: 6, Key: "result", Title: "结果与 Glance 命令", Status: "pending"},
	}
}

func (s *Store) Create(st *State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := s.RunDir(st.ID)
	if err := os.MkdirAll(filepath.Join(dir, "logs"), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "screenshots"), 0o755); err != nil {
		return err
	}
	return s.writeLocked(st)
}

func (s *Store) Save(st *State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeLocked(st)
}

func (s *Store) writeLocked(st *State) error {
	st.UpdatedAt = time.Now()
	dir := s.RunDir(st.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "state.json.tmp")
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "state.json"))
}

func (s *Store) Load(id string) (*State, error) {
	raw, err := os.ReadFile(filepath.Join(s.RunDir(id), "state.json"))
	if err != nil {
		return nil, err
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func (s *Store) List() ([]*State, error) {
	dir := filepath.Join(s.root, "runs")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []*State{}, nil
		}
		return nil, err
	}
	out := []*State{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		st, err := s.Load(e.Name())
		if err != nil {
			continue
		}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (s *Store) AppendLog(id string, step int, line string) error {
	dir := filepath.Join(s.RunDir(id), "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, fmt.Sprintf("step-%d.log", step))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintln(f, line)
	return err
}

func (s *Store) ReadLog(id string, step int) (string, error) {
	raw, err := os.ReadFile(filepath.Join(s.RunDir(id), "logs", fmt.Sprintf("step-%d.log", step)))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return string(raw), nil
}
