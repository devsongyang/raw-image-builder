package qemuboot

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/devsongyang/openstack-image-builder/internal/cleanup"
	"github.com/devsongyang/openstack-image-builder/internal/execx"
)

type Result struct {
	SerialPath  string
	Screenshots []string
	Verdict     Verdict
}

func BootAndVerify(ctx context.Context, sess *cleanup.Session, log execx.Logger, raw, logDir, shotDir, welcome string) (Result, error) {
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(shotDir, 0o755); err != nil {
		return Result{}, err
	}
	serial := filepath.Join(logDir, "qemu-bios-serial.log")
	_ = os.Remove(serial)
	qmpPath := filepath.Join(logDir, "qmp-verify.sock")
	_ = os.Remove(qmpPath)

	args := []string{"-m", "2048", "-smp", "2", "-no-reboot",
		"-drive", fmt.Sprintf("file=%s,format=raw,if=virtio,cache=none", raw),
		"-display", "none", "-vga", "std",
		"-serial", "file:" + serial,
		"-qmp", "unix:" + qmpPath + ",server,nowait"}
	if _, err := os.Stat("/dev/kvm"); err == nil {
		args = append([]string{"-enable-kvm", "-cpu", "host"}, args...)
	}
	if log != nil {
		log("qemu-system-x86_64 " + fmt.Sprint(args))
	}
	cmd := exec.CommandContext(ctx, "qemu-system-x86_64", args...)
	stderr, _ := os.Create(filepath.Join(logDir, "qemu-bios-stderr.log"))
	if stderr != nil {
		cmd.Stderr = stderr
		defer stderr.Close()
	}
	if err := cmd.Start(); err != nil {
		return Result{}, err
	}
	sess.TrackQEMU(cmd.Process.Pid)
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()

	qmp, err := waitQMP(qmpPath, 20*time.Second)
	if err != nil {
		return Result{}, err
	}
	defer qmp.Close()

	times := []struct {
		wait time.Duration
		name string
	}{
		{8 * time.Second, "qemu-bios-8s"},
		{17 * time.Second, "qemu-bios-25s"},
		{30 * time.Second, "qemu-bios-55s"},
	}
	var shots []string
	for _, t := range times {
		select {
		case <-ctx.Done():
			return Result{}, ctx.Err()
		case <-time.After(t.wait):
		}
		ppm := filepath.Join(shotDir, t.name+".ppm")
		png := filepath.Join(shotDir, t.name+".png")
		if err := qmp.screendump(ppm); err != nil {
			if log != nil {
				log("screendump failed: " + err.Error())
			}
		} else if err := ConvertPPMToPNG(ppm, png); err != nil {
			if log != nil {
				log("ppm to png failed: " + err.Error())
			}
		} else {
			shots = append(shots, png)
			if log != nil {
				log("screenshot " + png)
			}
		}
	}
	_ = qmp.quit()

	serialTxt := ""
	if rawb, err := os.ReadFile(serial); err == nil {
		serialTxt = string(rawb)
	}
	v := EvaluateSerial(serialTxt, welcome)
	_ = os.WriteFile(filepath.Join(logDir, "qemu-bios-verdict.txt"), []byte(v.Message+"\n"), 0o644)
	if log != nil {
		log(v.Message)
	}
	if !v.Pass {
		return Result{SerialPath: serial, Screenshots: shots, Verdict: v}, fmt.Errorf("%s", v.Message)
	}
	return Result{SerialPath: serial, Screenshots: shots, Verdict: v}, nil
}

type qmpClient struct {
	c net.Conn
}

func waitQMP(path string, timeout time.Duration) (*qmpClient, error) {
	deadline := time.Now().Add(timeout)
	var last error
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("unix", path, 2*time.Second)
		if err != nil {
			last = err
			time.Sleep(100 * time.Millisecond)
			continue
		}
		q := &qmpClient{c: c}
		if _, err := q.readJSON(); err != nil {
			c.Close()
			last = err
			continue
		}
		if _, err := q.cmd(map[string]any{"execute": "qmp_capabilities"}); err != nil {
			c.Close()
			return nil, err
		}
		return q, nil
	}
	return nil, fmt.Errorf("QMP connect failed: %v", last)
}

func (q *qmpClient) Close() { _ = q.c.Close() }

func (q *qmpClient) readJSON() (map[string]any, error) {
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 1)
	for {
		n, err := q.c.Read(tmp)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			continue
		}
		if tmp[0] == '\n' {
			break
		}
		buf = append(buf, tmp[0])
	}
	var msg map[string]any
	if err := json.Unmarshal(buf, &msg); err != nil {
		return nil, err
	}
	return msg, nil
}

func (q *qmpClient) cmd(obj map[string]any) (map[string]any, error) {
	raw, _ := json.Marshal(obj)
	raw = append(raw, '\n')
	if _, err := q.c.Write(raw); err != nil {
		return nil, err
	}
	for {
		msg, err := q.readJSON()
		if err != nil {
			return nil, err
		}
		if _, ok := msg["return"]; ok {
			return msg, nil
		}
		if _, ok := msg["error"]; ok {
			return msg, fmt.Errorf("qmp error: %v", msg["error"])
		}
	}
}

func (q *qmpClient) screendump(path string) error {
	_, err := q.cmd(map[string]any{
		"execute":   "screendump",
		"arguments": map[string]any{"filename": path},
	})
	return err
}

func (q *qmpClient) quit() error {
	_, err := q.cmd(map[string]any{"execute": "quit"})
	return err
}
