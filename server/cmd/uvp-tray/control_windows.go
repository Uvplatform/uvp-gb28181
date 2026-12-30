package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/getlantern/systray"
	"golang.org/x/sys/windows"
)

var errWindowClosed = errors.New("控制窗口提前关闭，未收到完成结果，请先查看服务状态")

func handleRestart() {
	if !actionMu.TryLock() {
		msgBox("UVP-GB28181 · 重启服务", "上一个操作还在执行中，请稍后再试。")
		return
	}
	systray.SetTooltip("UVP-GB28181 · 正在重启服务…")
	res, err := runControlWindow("restart", actionTimeout("restart"))
	if res.ok() {
		systray.SetTooltip("UVP-GB28181 · 服务运行中")
	} else {
		systray.SetTooltip("UVP-GB28181 · 重启未完成")
	}
	actionMu.Unlock()
	if err != nil {
		msgBox("UVP-GB28181 · 重启未完成", err.Error())
	}
}

// START creates a real console. /wait lets us detect an aborted window even
// when Windows Terminal changes its title. Read the marker before PAUSE so
// neither an open console nor inherited service pipes hold the action lock.
func runControlWindow(action string, timeout time.Duration) (res actionResult, err error) {
	res = actionResult{action: action, code: -1}
	start := time.Now()
	logf("%s 开始", action)
	defer func() {
		res.elapsed = time.Since(start)
		logf("%s 结束 耗时=%s 退出码=%d 超时=%v err=%v", action, res.elapsed.Round(time.Millisecond), res.code, res.timedOut, err)
	}()
	args := []string{"/d", "/c", "start", "", "/wait", "cmd.exe", "/d", "/c"}
	var envName string
	switch action {
	case "restart":
		args = append(args, `.\start.cmd`, "restart")
		envName = "UVP_RESTART_MARKER"
	case "stop":
		args = append(args, `.\stop.cmd`)
		envName = stopMarkerEnv
	default:
		return res, errors.New("未知服务操作")
	}
	dir := filepath.Join(rootDir, "logs")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return res, err
	}
	marker := filepath.Join(dir, fmt.Sprintf("uvp-%s-%d-%d.result", action, os.Getpid(), start.UnixNano()))
	defer os.Remove(marker)
	cmd := exec.Command("cmd.exe", args...)
	cmd.Dir = rootDir
	cmd.Env = append(os.Environ(), envName+"="+marker)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		return res, err
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	closed := false
	for {
		if b, err := os.ReadFile(marker); err == nil {
			if code, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				res.code = code
				return res, nil
			}
		}
		if closed {
			return res, errWindowClosed
		}
		select {
		case <-done:
			closed = true
		case <-deadline.C:
			res.timedOut = true
			return res, errors.New("等待服务操作结果超时，请检查控制窗口和服务状态")
		case <-tick.C:
		}
	}
}
