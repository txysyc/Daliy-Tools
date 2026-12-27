//go:build !windows

package donut

import (
	"os"
	"os/exec"
	"path/filepath"
)

func hideConsoleWindow(cmd *exec.Cmd) {}

func attachToJob(cmd *exec.Cmd) {}

func detectXrayPath() string {
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), "xray")
		if fileExists(cand) {
			return cand
		}
	}
	if p, err := exec.LookPath("xray"); err == nil && fileExists(p) {
		return p
	}
	return ""
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
