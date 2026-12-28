// Package appdata manages the unified DailyTools data directory (2FA vault and
// offline GeoIP databases) and supports safe, cross-volume migration.
package appdata

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	// VaultFileName is the encrypted 2FA account store filename.
	VaultFileName = "accounts.vault"
	// ChatGPTVaultFileName is the encrypted ChatGPT account store filename.
	ChatGPTVaultFileName = "chatgpt.vault"
	// GeoIPDirName is the subdirectory storing offline MaxMind MMDB files.
	GeoIPDirName = "geoip"
	// BinDirName is the subdirectory storing optional downloaded binaries (e.g. xray.exe).
	BinDirName = "bin"
	// XrayFileName is the Xray-core executable filename on Windows.
	XrayFileName = "xray.exe"
	// ConfigFileName stores bootstrap settings such as a custom data_dir.
	ConfigFileName = "config.json"

	geoIPCityFile = "GeoLite2-City.mmdb"
	geoIPASNFile  = "GeoLite2-ASN.mmdb"
)

type bootstrapConfig struct {
	DataDir string `json:"data_dir,omitempty"`
}

// MigrateReport describes what was moved during a data directory migration.
type MigrateReport struct {
	FromDir           string
	ToDir             string
	MovedVault        bool
	MovedChatGPTVault bool
	MovedGeoIP        []string
	MovedXray         bool
}

// Manager isolates data directory resolution and migration around a fixed defaultDir.
// Production code uses the package-level helpers backed by DefaultDir().
type Manager struct {
	defaultDir string
}

// NewManager creates a Manager rooted at the given defaultDir (useful for tests).
func NewManager(defaultDir string) *Manager {
	return &Manager{defaultDir: filepath.Clean(defaultDir)}
}

var defaultManager = func() *Manager {
	return NewManager(systemDefaultDir())
}()

// DefaultDir returns the OS default DailyTools data directory (%LOCALAPPDATA%\DailyTools).
func DefaultDir() string { return defaultManager.DefaultDir() }

// BootstrapConfigPath returns the path to the bootstrap config.json file.
func BootstrapConfigPath() string { return defaultManager.BootstrapConfigPath() }

// DataDir returns the currently active DailyTools data directory.
func DataDir() string { return defaultManager.DataDir() }

// IsCustomDir reports whether DataDir differs from DefaultDir.
func IsCustomDir() bool { return defaultManager.IsCustomDir() }

// VaultPath returns the full path to accounts.vault in the active data directory.
func VaultPath() string { return defaultManager.VaultPath() }

// ChatGPTVaultPath returns the full path to chatgpt.vault in the active data directory.
func ChatGPTVaultPath() string { return defaultManager.ChatGPTVaultPath() }

// GeoIPDir returns the full path to the geoip subdirectory in the active data directory.
func GeoIPDir() string { return defaultManager.GeoIPDir() }

// BinDir returns the full path to the bin subdirectory in the active data directory.
func BinDir() string { return defaultManager.BinDir() }

// XrayPath returns the full path to bin/xray.exe in the active data directory.
func XrayPath() string { return defaultManager.XrayPath() }

// Migrate safely migrates accounts.vault and geoip/*.mmdb to targetDir.
func Migrate(targetDir string) (MigrateReport, error) { return defaultManager.Migrate(targetDir) }

func (m *Manager) DefaultDir() string {
	return m.defaultDir
}

func (m *Manager) BootstrapConfigPath() string {
	return filepath.Join(m.defaultDir, ConfigFileName)
}

func (m *Manager) DataDir() string {
	cfg, err := m.readConfig()
	if err != nil {
		return m.defaultDir
	}
	dir := strings.TrimSpace(cfg.DataDir)
	if dir == "" || !filepath.IsAbs(dir) {
		return m.defaultDir
	}
	return filepath.Clean(dir)
}

func (m *Manager) IsCustomDir() bool {
	return !samePath(m.DataDir(), m.defaultDir)
}

func (m *Manager) VaultPath() string {
	return filepath.Join(m.DataDir(), VaultFileName)
}

func (m *Manager) ChatGPTVaultPath() string {
	return filepath.Join(m.DataDir(), ChatGPTVaultFileName)
}

func (m *Manager) GeoIPDir() string {
	return filepath.Join(m.DataDir(), GeoIPDirName)
}

func (m *Manager) BinDir() string {
	return filepath.Join(m.DataDir(), BinDirName)
}

func (m *Manager) XrayPath() string {
	return filepath.Join(m.BinDir(), XrayFileName)
}

func (m *Manager) readConfig() (bootstrapConfig, error) {
	var cfg bootstrapConfig
	b, err := os.ReadFile(m.BootstrapConfigPath())
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func (m *Manager) writeConfig(dataDir string) error {
	if err := os.MkdirAll(m.defaultDir, 0o700); err != nil {
		return fmt.Errorf("创建配置目录失败：%w", err)
	}
	var cfg bootstrapConfig
	if dataDir != "" && !samePath(dataDir, m.defaultDir) {
		cfg.DataDir = filepath.Clean(dataDir)
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp, err := os.CreateTemp(m.defaultDir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("写入配置失败：%w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("写入配置失败：%w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("同步配置失败：%w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭配置临时文件失败：%w", err)
	}
	if err := os.Rename(tmpName, m.BootstrapConfigPath()); err != nil {
		return fmt.Errorf("更新配置文件失败：%w", err)
	}
	return nil
}

// Migrate moves accounts.vault and geoip/*.mmdb from the active directory into targetDir,
// verifies SHA-256 checksums before updating config.json, and refuses conflicting vaults.
func (m *Manager) Migrate(targetDir string) (MigrateReport, error) {
	targetDir = strings.TrimSpace(targetDir)
	if targetDir == "" {
		return MigrateReport{}, errors.New("目标目录不能为空")
	}
	if !filepath.IsAbs(targetDir) {
		return MigrateReport{}, errors.New("目标目录必须是绝对路径")
	}
	from := filepath.Clean(m.DataDir())
	to := filepath.Clean(targetDir)
	if samePath(from, to) {
		return MigrateReport{}, errors.New("目标目录与当前数据目录相同")
	}
	if isSubPath(from, to) || isSubPath(to, from) {
		return MigrateReport{}, errors.New("目标目录不能与当前数据目录互为父子目录")
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return MigrateReport{}, fmt.Errorf("无法创建目标目录：%w", err)
	}

	report := MigrateReport{FromDir: from, ToDir: to}
	srcVault := filepath.Join(from, VaultFileName)
	dstVault := filepath.Join(to, VaultFileName)
	srcVaultExists := regularFileExists(srcVault)
	dstVaultExists := regularFileExists(dstVault)

	// Protect against silently overwriting a different 2FA vault in targetDir.
	if srcVaultExists && dstVaultExists {
		srcSum, err := fileSHA256(srcVault)
		if err != nil {
			return MigrateReport{}, fmt.Errorf("读取源账户库失败：%w", err)
		}
		dstSum, err := fileSHA256(dstVault)
		if err != nil {
			return MigrateReport{}, fmt.Errorf("读取目标账户库失败：%w", err)
		}
		if !bytes.Equal(srcSum[:], dstSum[:]) {
			return MigrateReport{}, errors.New("目标目录已存在不同的 accounts.vault，已中止迁移以防覆盖 2FA 账户")
		}
	}

	if srcVaultExists {
		if !dstVaultExists {
			if err := copyFileVerified(srcVault, dstVault); err != nil {
				return MigrateReport{}, fmt.Errorf("迁移 accounts.vault 失败：%w", err)
			}
		}
		report.MovedVault = true
	}

	srcGPTVault := filepath.Join(from, ChatGPTVaultFileName)
	dstGPTVault := filepath.Join(to, ChatGPTVaultFileName)
	srcGPTExists := regularFileExists(srcGPTVault)
	dstGPTExists := regularFileExists(dstGPTVault)

	// Protect against silently overwriting a different ChatGPT vault in targetDir.
	if srcGPTExists && dstGPTExists {
		srcSum, err := fileSHA256(srcGPTVault)
		if err != nil {
			return MigrateReport{}, fmt.Errorf("读取源 ChatGPT 账户库失败：%w", err)
		}
		dstSum, err := fileSHA256(dstGPTVault)
		if err != nil {
			return MigrateReport{}, fmt.Errorf("读取目标 ChatGPT 账户库失败：%w", err)
		}
		if !bytes.Equal(srcSum[:], dstSum[:]) {
			return MigrateReport{}, errors.New("目标目录已存在不同的 chatgpt.vault，已中止迁移以防覆盖 ChatGPT 账户")
		}
	}

	if srcGPTExists {
		if !dstGPTExists {
			if err := copyFileVerified(srcGPTVault, dstGPTVault); err != nil {
				return MigrateReport{}, fmt.Errorf("迁移 chatgpt.vault 失败：%w", err)
			}
		}
		report.MovedChatGPTVault = true
	}

	srcGeoDir := filepath.Join(from, GeoIPDirName)
	dstGeoDir := filepath.Join(to, GeoIPDirName)
	var copiedGeo []string
	for _, name := range []string{geoIPCityFile, geoIPASNFile} {
		srcPath := filepath.Join(srcGeoDir, name)
		if !regularFileExists(srcPath) {
			continue
		}
		if err := os.MkdirAll(dstGeoDir, 0o700); err != nil {
			return MigrateReport{}, fmt.Errorf("创建目标 geoip 目录失败：%w", err)
		}
		dstPath := filepath.Join(dstGeoDir, name)
		if err := copyFileVerified(srcPath, dstPath); err != nil {
			return MigrateReport{}, fmt.Errorf("迁移 %s 失败：%w", name, err)
		}
		copiedGeo = append(copiedGeo, name)
	}
	report.MovedGeoIP = copiedGeo

	srcBinDir := filepath.Join(from, BinDirName)
	dstBinDir := filepath.Join(to, BinDirName)
	srcXray := filepath.Join(srcBinDir, XrayFileName)
	dstXray := filepath.Join(dstBinDir, XrayFileName)
	if regularFileExists(srcXray) {
		if err := os.MkdirAll(dstBinDir, 0o700); err != nil {
			return MigrateReport{}, fmt.Errorf("创建目标 bin 目录失败：%w", err)
		}
		if err := copyFileVerified(srcXray, dstXray); err != nil {
			return MigrateReport{}, fmt.Errorf("迁移 %s 失败：%w", XrayFileName, err)
		}
		report.MovedXray = true
	}

	// Persist the new location before removing any source files.
	if err := m.writeConfig(to); err != nil {
		return MigrateReport{}, err
	}

	// Best-effort cleanup of migrated files in the old directory.
	if report.MovedVault {
		_ = os.Remove(srcVault)
		_ = os.Remove(srcVault + ".lock")
	}
	if report.MovedChatGPTVault {
		_ = os.Remove(srcGPTVault)
		_ = os.Remove(srcGPTVault + ".lock")
	}
	for _, name := range copiedGeo {
		_ = os.Remove(filepath.Join(srcGeoDir, name))
	}
	if len(copiedGeo) > 0 {
		removeDirIfEmpty(srcGeoDir)
	}
	if report.MovedXray {
		_ = os.Remove(srcXray)
		removeDirIfEmpty(srcBinDir)
	}
	return report, nil
}

func copyFileVerified(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, ".migrate-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	srcHash := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, srcHash), in)
	if err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	dstSum, err := fileSHA256(tmpName)
	if err != nil {
		return err
	}
	var srcSum [sha256.Size]byte
	copy(srcSum[:], srcHash.Sum(nil))
	if !bytes.Equal(srcSum[:], dstSum[:]) {
		return fmt.Errorf("校验失败（已写入 %d 字节）", written)
	}
	return os.Rename(tmpName, dst)
}

func fileSHA256(path string) ([sha256.Size]byte, error) {
	var zero [sha256.Size]byte
	f, err := os.Open(path)
	if err != nil {
		return zero, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return zero, err
	}
	var sum [sha256.Size]byte
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

func regularFileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func removeDirIfEmpty(dir string) {
	entries, err := os.ReadDir(dir)
	if err == nil && len(entries) == 0 {
		_ = os.Remove(dir)
	}
}

func samePath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	return strings.EqualFold(ca, cb)
}

func isSubPath(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	rel = strings.ToLower(rel)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	return true
}
