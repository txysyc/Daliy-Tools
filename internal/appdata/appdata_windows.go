//go:build windows

package appdata

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func systemDefaultDir() string {
	if dir, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0); err == nil && dir != "" {
		return filepath.Join(dir, "DailyTools")
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		return filepath.Join(local, "DailyTools")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "AppData", "Local", "DailyTools")
	}
	return filepath.Join(".", "DailyTools")
}
