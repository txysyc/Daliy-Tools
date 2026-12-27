package donut

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// GeoIPCityFileName is the MaxMind city database filename.
	GeoIPCityFileName = "GeoLite2-City.mmdb"
	// GeoIPASNFileName is the MaxMind ASN database filename.
	GeoIPASNFileName = "GeoLite2-ASN.mmdb"
)

var defaultGeoIPSources = map[string][]string{
	GeoIPCityFileName: {
		"https://github.com/P3TERX/GeoLite.mmdb/raw/download/GeoLite2-City.mmdb",
		"https://cdn.jsdelivr.net/gh/P3TERX/GeoLite.mmdb@download/GeoLite2-City.mmdb",
	},
	GeoIPASNFileName: {
		"https://github.com/P3TERX/GeoLite.mmdb/raw/download/GeoLite2-ASN.mmdb",
		"https://cdn.jsdelivr.net/gh/P3TERX/GeoLite.mmdb@download/GeoLite2-ASN.mmdb",
	},
}

// GeoIPDownloadProgress reports live progress for an offline MMDB download.
type GeoIPDownloadProgress struct {
	FileName   string
	FileIndex  int
	TotalFiles int
	Downloaded int64
	TotalBytes int64
	Stage      string
}

// Format returns a short Chinese status line for UI display.
func (p GeoIPDownloadProgress) Format() string {
	if p.Stage != "" {
		return p.Stage
	}
	if p.TotalBytes > 0 {
		pct := float64(p.Downloaded) * 100 / float64(p.TotalBytes)
		return fmt.Sprintf("正在下载 %s (%.1f / %.1f MB · %.0f%%)", p.FileName,
			float64(p.Downloaded)/(1024*1024), float64(p.TotalBytes)/(1024*1024), pct)
	}
	return fmt.Sprintf("正在下载 %s (%.1f MB)", p.FileName, float64(p.Downloaded)/(1024*1024))
}

// DownloadGeoIP fetches missing (or all when force is true) GeoLite2 MMDB databases
// into targetDir using proxyURL (or the detected OS proxy when empty), validates each
// file as a readable MMDB before replacing it atomically, and reloads LocalGeoIP.
func DownloadGeoIP(ctx context.Context, targetDir, proxyURL string, force bool, onProgress func(GeoIPDownloadProgress)) error {
	return downloadGeoIPFrom(ctx, targetDir, proxyURL, force, defaultGeoIPSources, onProgress)
}

func downloadGeoIPFrom(
	ctx context.Context,
	targetDir, proxyURL string,
	force bool,
	sources map[string][]string,
	onProgress func(GeoIPDownloadProgress),
) error {
	if strings.TrimSpace(targetDir) == "" {
		targetDir = DefaultGeoIPDir()
	}
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		return fmt.Errorf("创建 GeoIP 目录失败：%w", err)
	}

	var targets []string
	for _, name := range []string{GeoIPCityFileName, GeoIPASNFileName} {
		if force || !fileExists(filepath.Join(targetDir, name)) {
			targets = append(targets, name)
		}
	}
	if len(targets) == 0 {
		ReloadLocalGeoIP(targetDir)
		return nil
	}

	client := newGeoIPHTTPClient(proxyURL)
	for i, name := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		urls := sources[name]
		if len(urls) == 0 {
			return fmt.Errorf("未配置 %s 的下载地址", name)
		}
		dst := filepath.Join(targetDir, name)
		var lastErr error
		ok := false
		for _, rawURL := range urls {
			if err := ctx.Err(); err != nil {
				return err
			}
			err := downloadAndValidateMMDB(ctx, client, rawURL, name, dst, i+1, len(targets), onProgress)
			if err == nil {
				ok = true
				break
			}
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			lastErr = err
		}
		if !ok {
			if lastErr == nil {
				lastErr = errors.New("所有下载源均失败")
			}
			return fmt.Errorf("下载 %s 失败：%w", name, lastErr)
		}
	}

	ReloadLocalGeoIP(targetDir)
	return nil
}

func newGeoIPHTTPClient(proxyURL string) *http.Client {
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
	}
	raw := strings.TrimSpace(proxyURL)
	if raw == "" {
		raw = detectSystemProxy()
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
		Timeout:   5 * time.Minute,
	}
}

func downloadAndValidateMMDB(
	ctx context.Context,
	client *http.Client,
	rawURL, fileName, dstPath string,
	fileIdx, totalFiles int,
	onProgress func(GeoIPDownloadProgress),
) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "DailyTools/1.0")

	if onProgress != nil {
		onProgress(GeoIPDownloadProgress{
			FileName:   fileName,
			FileIndex:  fileIdx,
			TotalFiles: totalFiles,
			Stage:      fmt.Sprintf("正在连接下载源获取 %s (%d/%d)...", fileName, fileIdx, totalFiles),
		})
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	tmpPath := dstPath + ".download.tmp"
	_ = os.Remove(tmpPath)
	out, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	cleanup := func() {
		_ = out.Close()
		_ = os.Remove(tmpPath)
	}

	buf := make([]byte, 32*1024)
	var downloaded int64
	lastTick := time.Now()
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := out.Write(buf[:n]); writeErr != nil {
				cleanup()
				return writeErr
			}
			downloaded += int64(n)
			if onProgress != nil && time.Since(lastTick) >= 120*time.Millisecond {
				lastTick = time.Now()
				onProgress(GeoIPDownloadProgress{
					FileName:   fileName,
					FileIndex:  fileIdx,
					TotalFiles: totalFiles,
					Downloaded: downloaded,
					TotalBytes: resp.ContentLength,
				})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			cleanup()
			return readErr
		}
	}
	if err := out.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}

	if onProgress != nil {
		onProgress(GeoIPDownloadProgress{
			FileName:   fileName,
			FileIndex:  fileIdx,
			TotalFiles: totalFiles,
			Downloaded: downloaded,
			TotalBytes: resp.ContentLength,
			Stage:      fmt.Sprintf("正在校验 %s...", fileName),
		})
	}
	if _, err := OpenMMDB(tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("文件校验失败（非有效 MMDB）：%w", err)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
