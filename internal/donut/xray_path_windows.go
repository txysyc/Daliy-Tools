//go:build windows

package donut

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"dailytools/internal/appdata"
)

var (
	jobOnce   sync.Once
	jobHandle windows.Handle
)

func hideConsoleWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

func getKillOnCloseJob() windows.Handle {
	jobOnce.Do(func() {
		h, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			return
		}
		var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(
			h,
			windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)),
			uint32(unsafe.Sizeof(info)),
		); err != nil {
			_ = windows.CloseHandle(h)
			return
		}
		jobHandle = h
	})
	return jobHandle
}

// attachToJob binds a started child process to a kill-on-close Job Object so
// xray.exe cannot linger as an orphan if DonutSubTool exits abruptly.
func attachToJob(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	job := getKillOnCloseJob()
	if job == 0 {
		return
	}
	proc, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE,
		false,
		uint32(cmd.Process.Pid),
	)
	if err != nil {
		return
	}
	defer windows.CloseHandle(proc)
	_ = windows.AssignProcessToJobObject(job, proc)
}

func detectXrayPath() string {
	// 0. Managed data directory (bin/xray.exe).
	if managed := appdata.XrayPath(); fileExists(managed) {
		return managed
	}

	// 1. Alongside this executable.
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), "xray.exe")
		if fileExists(cand) {
			return cand
		}
	}

	// 2. PATH lookup.
	if p, err := exec.LookPath("xray.exe"); err == nil && fileExists(p) {
		return p
	}
	if p, err := exec.LookPath("xray"); err == nil && fileExists(p) {
		return p
	}

	// 3. Donut Browser install directory from Windows uninstall registry.
	roots := []struct {
		key  registry.Key
		path string
	}{
		{registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.LOCAL_MACHINE, `Software\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.LOCAL_MACHINE, `Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
	}
	for _, r := range roots {
		k, err := registry.OpenKey(r.key, r.path, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		names, err := k.ReadSubKeyNames(-1)
		_ = k.Close()
		if err != nil {
			continue
		}
		for _, sub := range names {
			sk, err := registry.OpenKey(r.key, r.path+`\`+sub, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			disp, _, _ := sk.GetStringValue("DisplayName")
			loc, _, _ := sk.GetStringValue("InstallLocation")
			icon, _, _ := sk.GetStringValue("DisplayIcon")
			_ = sk.Close()
			if !strings.Contains(strings.ToLower(disp), "donut") {
				continue
			}
			for _, raw := range []string{loc, icon} {
				raw = strings.Trim(strings.TrimSpace(raw), `"`)
				if raw == "" {
					continue
				}
				dir := raw
				if strings.HasSuffix(strings.ToLower(dir), ".exe") {
					dir = filepath.Dir(dir)
				}
				cand := filepath.Join(dir, "xray.exe")
				if fileExists(cand) {
					return cand
				}
			}
		}
	}

	// 4. Common install locations.
	fallbacks := []string{
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Donut", "xray.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Donut", "xray.exe"),
	}
	for _, cand := range fallbacks {
		if fileExists(cand) {
			return cand
		}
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
