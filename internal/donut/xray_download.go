package donut

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dailytools/internal/appdata"
)

const defaultXrayDownloadURL = "https://github.com/XTLS/Xray-core/releases/latest/download/Xray-windows-64.zip"

// DefaultXrayPath returns the managed xray.exe path inside the active DailyTools data directory.
func DefaultXrayPath() string {
	return appdata.XrayPath()
}

// XrayDownloadProgress reports live progress while downloading and extracting xray.exe.
type XrayDownloadProgress struct {
	Downloaded int64
	TotalBytes int64
	Stage      string
}

// Format returns a short Chinese status line for UI display.
func (p XrayDownloadProgress) Format() string {
	if p.Stage != "" {
		return p.Stage
	}
	if p.TotalBytes > 0 {
		pct := float64(p.Downloaded) * 100 / float64(p.TotalBytes)
		return fmt.Sprintf("正在下载 Xray-windows-64.zip (%.1f / %.1f MB · %.0f%%)",
			float64(p.Downloaded)/(1024*1024), float64(p.TotalBytes)/(1024*1024), pct)
	}
	return fmt.Sprintf("正在下载 Xray-windows-64.zip (%.1f MB)", float64(p.Downloaded)/(1024*1024))
}

// DownloadXray fetches the latest official Xray-windows-64.zip using proxyURL
// (or the detected OS proxy when empty), extracts and validates xray.exe, and
// atomically writes it to targetPath (defaulting to DefaultXrayPath()).
func DownloadXray(ctx context.Context, targetPath, proxyURL string, onProgress func(XrayDownloadProgress)) (string, error) {
	return downloadXrayFrom(ctx, targetPath, proxyURL, defaultXrayDownloadURL, onProgress)
}

func downloadXrayFrom(
	ctx context.Context,
	targetPath, proxyURL, rawURL string,
	onProgress func(XrayDownloadProgress),
) (string, error) {
	if strings.TrimSpace(targetPath) == "" {
		targetPath = DefaultXrayPath()
	}
	targetDir := filepath.Dir(targetPath)
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		return "", fmt.Errorf("创建 Xray 目录失败：%w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "DailyTools/1.0")

	if onProgress != nil {
		onProgress(XrayDownloadProgress{Stage: "正在连接 XTLS/Xray-core 官方发布页..."})
	}

	client := newGeoIPHTTPClient(proxyURL)
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "", err
		}
		return "", fmt.Errorf("下载 Xray 失败：%w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载 Xray 失败：HTTP %d", resp.StatusCode)
	}

	zipTmp := targetPath + ".zip.tmp"
	_ = os.Remove(zipTmp)
	zf, err := os.Create(zipTmp)
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败：%w", err)
	}
	cleanupZip := func() {
		_ = zf.Close()
		_ = os.Remove(zipTmp)
	}
	defer os.Remove(zipTmp)

	buf := make([]byte, 32*1024)
	var downloaded int64
	lastTick := time.Now()
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := zf.Write(buf[:n]); writeErr != nil {
				cleanupZip()
				return "", fmt.Errorf("写入临时文件失败：%w", writeErr)
			}
			downloaded += int64(n)
			if onProgress != nil && time.Since(lastTick) >= 120*time.Millisecond {
				lastTick = time.Now()
				onProgress(XrayDownloadProgress{
					Downloaded: downloaded,
					TotalBytes: resp.ContentLength,
				})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			cleanupZip()
			return "", readErr
		}
	}
	if err := zf.Sync(); err != nil {
		cleanupZip()
		return "", err
	}
	if err := zf.Close(); err != nil {
		return "", err
	}

	if onProgress != nil {
		onProgress(XrayDownloadProgress{
			Downloaded: downloaded,
			TotalBytes: resp.ContentLength,
			Stage:      "正在解压并校验 xray.exe...",
		})
	}

	if err := extractAndVerifyXray(zipTmp, targetPath); err != nil {
		return "", err
	}
	return targetPath, nil
}

func extractAndVerifyXray(zipPath, targetPath string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("压缩包校验失败：%w", err)
	}
	defer zr.Close()

	var match *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Base(f.Name), appdata.XrayFileName) {
			match = f
			break
		}
	}
	if match == nil {
		return errors.New("压缩包中未找到 xray.exe")
	}

	rc, err := match.Open()
	if err != nil {
		return fmt.Errorf("读取 xray.exe 失败：%w", err)
	}
	defer rc.Close()

	exeTmp := targetPath + ".download.tmp"
	_ = os.Remove(exeTmp)
	out, err := os.OpenFile(exeTmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return fmt.Errorf("创建 xray.exe 临时文件失败：%w", err)
	}
	cleanupExe := func() {
		_ = out.Close()
		_ = os.Remove(exeTmp)
	}

	written, err := io.Copy(out, rc)
	if err != nil {
		cleanupExe()
		return fmt.Errorf("解压 xray.exe 失败：%w", err)
	}
	if written < 2 {
		cleanupExe()
		return errors.New("解压出的 xray.exe 文件异常（过小）")
	}
	if err := out.Sync(); err != nil {
		cleanupExe()
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(exeTmp)
		return err
	}

	// Verify Windows PE header magic ("MZ").
	hdr := make([]byte, 2)
	vf, err := os.Open(exeTmp)
	if err != nil {
		_ = os.Remove(exeTmp)
		return err
	}
	_, err = io.ReadFull(vf, hdr)
	_ = vf.Close()
	if err != nil || hdr[0] != 'M' || hdr[1] != 'Z' {
		_ = os.Remove(exeTmp)
		return errors.New("校验失败：提取的 xray.exe 不是有效的 Windows 可执行文件")
	}

	if err := os.Rename(exeTmp, targetPath); err != nil {
		_ = os.Remove(exeTmp)
		return fmt.Errorf("保存 xray.exe 失败：%w", err)
	}
	return nil
}
