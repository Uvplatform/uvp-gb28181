package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Exercise the real console launcher against isolated scripts under a Unicode path.
func TestControlWindowResult(t *testing.T) {
	oldRoot, oldLog := rootDir, logPath
	t.Cleanup(func() { rootDir, logPath = oldRoot, oldLog })
	rootDir = filepath.Join(t.TempDir(), "UVP 测试")
	if err := os.MkdirAll(filepath.Join(rootDir, "logs"), 0755); err != nil {
		t.Fatal(err)
	}
	logPath = filepath.Join(rootDir, "logs", "tray.log")
	for _, tc := range []struct {
		action, script, body string
		code                 int
		closed               bool
	}{
		{"restart", "start.cmd", `if "%~1"=="restart" >"%UVP_RESTART_MARKER%" echo 0`, 0, false},
		{"restart", "start.cmd", `>"%UVP_RESTART_MARKER%" echo 12`, 12, false},
		{"stop", "stop.cmd", `>"%UVP_STOP_MARKER%" echo 0`, 0, false},
		{"stop", "stop.cmd", "exit /b 1", -1, true},
	} {
		if err := os.WriteFile(filepath.Join(rootDir, tc.script), []byte("@echo off\r\n"+tc.body+"\r\n"), 0600); err != nil {
			t.Fatal(err)
		}
		res, err := runControlWindow(tc.action, 10*time.Second)
		if res.code != tc.code || (tc.closed && !errors.Is(err, errWindowClosed)) || (!tc.closed && err != nil) {
			t.Fatalf("%s code=%d err=%v", tc.action, res.code, err)
		}
	}
}
