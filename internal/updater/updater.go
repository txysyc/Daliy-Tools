// Package updater checks GitHub Releases for newer Daily Tools builds,
// verifies PE headers and SHA-256 checksums, and performs atomic in-place
// self-replacement on Windows.
package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"dailytools/internal/donut"
)

const (
	// DefaultRepo is the canonical GitHub repository slug (owner/name).
	DefaultRepo = "txysyc/Daliy-Tools"
	// PreferredAssetName is the primary Windows release asset filename.
	PreferredAssetName = "Daily-Tools-windows-amd64.exe"
	// ChecksumAssetName is the SHA-256 manifest published alongside each release.
	ChecksumAssetName = "SHA256SUMS.txt"

	stagedFileName = ".dailytools-update.exe"
	tempFileSuffix = ".tmp"
)

// ReleaseInfo summarizes the latest GitHub Release relative to currentVersion.
type ReleaseInfo struct {
	CurrentVersion string
	LatestVersion  string
	TagName        string
	HasUpdate      bool
	ReleaseURL     string
	Notes          string
	PublishedAt    string
	AssetName      string
	AssetURL       string
	AssetSize      int64
	ChecksumURL    string
}

// DownloadProgress reports live streaming progress while downloading an update.
type DownloadProgress struct {
	Downloaded int64
	TotalBytes int64
	Stage      string
}

// Format returns a short Chinese status line for UI display.
func (p DownloadProgress) Format() string {
	if p.Stage != "" {
		return p.Stage
	}
	if p.TotalBytes > 0 {
		pct := float64(p.Downloaded) * 100 / float64(p.TotalBytes)
		return fmt.Sprintf("正在下载更新 (%.1f / %.1f MB · %.0f%%)",
			float64(p.Downloaded)/(1024*1024), float64(p.TotalBytes)/(1024*1024), pct)
	}
	return fmt.Sprintf("正在下载更新 (%.1f MB)", float64(p.Downloaded)/(1024*1024))
}

type githubRelease struct {
	TagName     string        `json:"tag_name"`
	Name        string        `json:"name"`
	Body        string        `json:"body"`
	HTMLURL     string        `json:"html_url"`
	PublishedAt string        `json:"published_at"`
	Draft       bool          `json:"draft"`
	Prerelease  bool          `json:"prerelease"`
	Assets      []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// CompareVersion compares two semver strings (ignoring an optional leading 'v').
// Returns -1 if a < b, 0 if equal, and 1 if a > b.
func CompareVersion(a, b string) int {
	pa, okA := parseVersion(a)
	pb, okB := parseVersion(b)
	if !okA && !okB {
		return 0
	}
	if !okA {
		return -1
	}
	if !okB {
		return 1
	}
	for i := range 3 {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

func parseVersion(raw string) ([3]int, bool) {
	var out [3]int
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	if s == "" {
		return out, false
	}
	parts := strings.Split(s, ".")
	if len(parts) > 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func newHTTPClient(proxyURL string, timeout time.Duration) *http.Client {
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
	}
	raw := strings.TrimSpace(proxyURL)
	if raw == "" {
		raw = donut.DetectSystemProxy()
	}
	if raw != "" {
		if !strings.Contains(raw, "://") {
			raw = "http://" + raw
		}
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			tr.Proxy = func(req *http.Request) (*url.URL, error) {
				if req.URL != nil {
					host := req.URL.Hostname()
					if host == "127.0.0.1" || host == "localhost" || host == "::1" {
						return nil, nil
					}
				}
				return u, nil
			}
		}
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}
}

// CheckLatest queries GitHub Releases for the latest stable release of repo.
func CheckLatest(ctx context.Context, repo, currentVersion, proxyURL string) (ReleaseInfo, error) {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		repo = DefaultRepo
	}
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo)
	return checkLatestFrom(ctx, apiURL, currentVersion, proxyURL)
}

func checkLatestFrom(ctx context.Context, apiURL, currentVersion, proxyURL string) (ReleaseInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return ReleaseInfo{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "DailyTools/"+strings.TrimSpace(currentVersion))

	client := newHTTPClient(proxyURL, 20*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return ReleaseInfo{}, err
		}
		return ReleaseInfo{}, fmt.Errorf("检查更新失败：%w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return ReleaseInfo{}, errors.New("远程仓库暂未发布任何 Release")
	}
	if resp.StatusCode != http.StatusOK {
		return ReleaseInfo{}, fmt.Errorf("检查更新失败：GitHub 返回 HTTP %d", resp.StatusCode)
	}

	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return ReleaseInfo{}, fmt.Errorf("解析版本信息失败：%w", err)
	}

	latest := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v"), "V")
	if latest == "" {
		return ReleaseInfo{}, errors.New("发布信息缺少版本号标签")
	}

	info := ReleaseInfo{
		CurrentVersion: strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(currentVersion), "v"), "V"),
		LatestVersion:  latest,
		TagName:        rel.TagName,
		HasUpdate:      CompareVersion(currentVersion, latest) < 0,
		ReleaseURL:     rel.HTMLURL,
		Notes:          strings.TrimSpace(rel.Body),
		PublishedAt:    rel.PublishedAt,
	}

	// Pick preferred Windows EXE asset and optional SHA256SUMS.txt.
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, ChecksumAssetName) {
			info.ChecksumURL = a.BrowserDownloadURL
		}
		if strings.EqualFold(a.Name, PreferredAssetName) {
			info.AssetName = a.Name
			info.AssetURL = a.BrowserDownloadURL
			info.AssetSize = a.Size
		}
	}
	if info.AssetURL == "" {
		for _, a := range rel.Assets {
			lower := strings.ToLower(a.Name)
			if strings.HasSuffix(lower, ".exe") {
				info.AssetName = a.Name
				info.AssetURL = a.BrowserDownloadURL
				info.AssetSize = a.Size
				break
			}
		}
	}
	if info.HasUpdate && info.AssetURL == "" {
		return ReleaseInfo{}, fmt.Errorf("发现新版本 v%s，但未找到 Windows 可执行文件资产", latest)
	}
	return info, nil
}

// DownloadUpdate downloads info.AssetURL into targetDir (defaulting to the current
// executable's directory for atomic same-volume rename), verifies its PE header
// and optional SHA-256 checksum, and returns the staged binary path.
func DownloadUpdate(ctx context.Context, info ReleaseInfo, targetDir, proxyURL string, onProgress func(DownloadProgress)) (string, error) {
	if strings.TrimSpace(info.AssetURL) == "" {
		return "", errors.New("更新地址为空")
	}
	if strings.TrimSpace(targetDir) == "" {
		exe, err := os.Executable()
		if err != nil {
			return "", fmt.Errorf("无法定位当前程序路径：%w", err)
		}
		targetDir = filepath.Dir(exe)
	}
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		return "", err
	}

	client := newHTTPClient(proxyURL, 5*time.Minute)
	var expectedHash string
	if strings.TrimSpace(info.ChecksumURL) != "" {
		if onProgress != nil {
			onProgress(DownloadProgress{Stage: "正在获取校验清单 SHA256SUMS.txt..."})
		}
		h, err := fetchExpectedSHA256(ctx, client, info.ChecksumURL, info.AssetName)
		if err != nil {
			return "", fmt.Errorf("获取校验值失败：%w", err)
		}
		expectedHash = h
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.AssetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "DailyTools/"+strings.TrimSpace(info.CurrentVersion))

	if onProgress != nil {
		onProgress(DownloadProgress{Stage: fmt.Sprintf("正在连接下载 v%s...", info.LatestVersion)})
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "", err
		}
		return "", fmt.Errorf("下载更新失败：%w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载更新失败：HTTP %d", resp.StatusCode)
	}

	total := resp.ContentLength
	if total <= 0 {
		total = info.AssetSize
	}

	staged := filepath.Join(targetDir, stagedFileName)
	tmpPath := staged + tempFileSuffix
	_ = os.Remove(tmpPath)
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return "", fmt.Errorf("创建更新临时文件失败：%w", err)
	}
	cleanup := func() {
		_ = out.Close()
		_ = os.Remove(tmpPath)
	}

	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	var downloaded int64
	lastTick := time.Now()
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := out.Write(buf[:n]); writeErr != nil {
				cleanup()
				return "", fmt.Errorf("写入更新文件失败：%w", writeErr)
			}
			_, _ = hasher.Write(buf[:n])
			downloaded += int64(n)
			if onProgress != nil && time.Since(lastTick) >= 120*time.Millisecond {
				lastTick = time.Now()
				onProgress(DownloadProgress{Downloaded: downloaded, TotalBytes: total})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			cleanup()
			return "", readErr
		}
	}
	if err := out.Sync(); err != nil {
		cleanup()
		return "", err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}

	if onProgress != nil {
		onProgress(DownloadProgress{Downloaded: downloaded, TotalBytes: total, Stage: "正在校验文件完整性..."})
	}

	if err := verifyPEHeader(tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if expectedHash != "" {
		gotHash := strings.ToLower(hex.EncodeToString(hasher.Sum(nil)))
		if gotHash != expectedHash {
			_ = os.Remove(tmpPath)
			return "", fmt.Errorf("SHA-256 校验不匹配（期望 %s，实际 %s）", expectedHash[:12], gotHash[:12])
		}
	}

	_ = os.Remove(staged)
	if err := os.Rename(tmpPath, staged); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("准备更新文件失败：%w", err)
	}
	return staged, nil
}

func fetchExpectedSHA256(ctx context.Context, client *http.Client, checksumURL, assetName string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return "", err
	}
	return parseSHA256Sum(string(body), assetName)
}

func parseSHA256Sum(content, assetName string) (string, error) {
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if strings.EqualFold(filepath.Base(name), assetName) {
			sum := strings.ToLower(fields[0])
			if len(sum) != 64 {
				return "", errors.New("SHA-256 哈希长度异常")
			}
			return sum, nil
		}
	}
	return "", fmt.Errorf("校验清单中未找到 %s", assetName)
}

func verifyPEHeader(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var hdr [2]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil || hdr[0] != 'M' || hdr[1] != 'Z' {
		return errors.New("校验失败：下载的文件不是有效的 Windows 可执行文件")
	}
	return nil
}

// ApplyAndRestart replaces the running EXE with stagedPath, launches the updated
// binary, and invokes quitFn so the old instance exits cleanly.
func ApplyAndRestart(stagedPath string, quitFn func()) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("无法定位当前程序路径：%w", err)
	}
	lower := strings.ToLower(exe)
	if strings.Contains(lower, string(os.PathSeparator)+"go-build") {
		return errors.New("当前为开发运行模式（go run .），请先运行编译后的 Daily Tools.exe 再执行自更新")
	}
	err = applyUpdate(exe, stagedPath, func(path string) error {
		return exec.Command(path).Start()
	})
	if err != nil {
		return err
	}
	if quitFn != nil {
		quitFn()
	}
	return nil
}

func applyUpdate(currentExe, stagedExe string, launchFn func(string) error) error {
	if _, err := os.Stat(stagedExe); err != nil {
		return fmt.Errorf("更新文件不存在：%w", err)
	}
	backupExe := currentExe + ".old"
	_ = os.Remove(backupExe)
	if err := os.Rename(currentExe, backupExe); err != nil {
		return fmt.Errorf("无法替换当前程序（请确认具有写入权限）：%w", err)
	}
	if err := os.Rename(stagedExe, currentExe); err != nil {
		// Best-effort rollback so the user never loses their executable.
		_ = os.Rename(backupExe, currentExe)
		return fmt.Errorf("写入新版本失败（已回滚）：%w", err)
	}
	if launchFn != nil {
		if err := launchFn(currentExe); err != nil {
			return fmt.Errorf("新版本已替换，但自动启动失败（请手动重新打开）：%w", err)
		}
	}
	return nil
}

// CleanupOldBinary silently removes leftover .old backups and staged temp files
// from a previous in-place update.
func CleanupOldBinary() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cleanupAt(exe)
}

func cleanupAt(currentExe string) {
	dir := filepath.Dir(currentExe)
	_ = os.Remove(currentExe + ".old")
	_ = os.Remove(filepath.Join(dir, stagedFileName+tempFileSuffix))
	_ = os.Remove(filepath.Join(dir, stagedFileName))
}
