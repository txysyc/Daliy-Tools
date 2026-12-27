package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.0.1", "0.1.0", -1},
		{"v0.1.0", "0.1.0", 0},
		{"0.2.0", "0.1.9", 1},
		{"1.0.0", "0.99.99", 1},
		{"0.1.0", "v0.1.1", -1},
		{"1.2", "1.2.0", 0},
	}
	for _, tc := range cases {
		if got := CompareVersion(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersion(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCheckDownloadVerifyAndApply(t *testing.T) {
	validExe := append([]byte("MZ"), bytes.Repeat([]byte("A"), 256)...)
	sumBytes := sha256.Sum256(validExe)
	validHash := hex.EncodeToString(sumBytes[:])
	badHash := strings.Repeat("0", 64)

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			rel := githubRelease{
				TagName: "v0.2.0",
				HTMLURL: srvURL + "/release/v0.2.0",
				Body:    "- 新增功能 A\n- 优化性能",
				Assets: []githubAsset{
					{Name: PreferredAssetName, Size: int64(len(validExe)), BrowserDownloadURL: srvURL + "/asset.exe"},
					{Name: ChecksumAssetName, BrowserDownloadURL: srvURL + "/SHA256SUMS.txt"},
				},
			}
			_ = json.NewEncoder(w).Encode(rel)
		case "/asset.exe":
			_, _ = w.Write(validExe)
		case "/bad.exe":
			_, _ = w.Write([]byte("<html>error</html>"))
		case "/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  %s\n", validHash, PreferredAssetName)
		case "/BADSUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  %s\n", badHash, PreferredAssetName)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	// 1. Check latest
	info, err := checkLatestFrom(context.Background(), srv.URL+"/latest", "0.1.0", "")
	if err != nil {
		t.Fatalf("checkLatestFrom failed: %v", err)
	}
	if !info.HasUpdate || info.LatestVersion != "0.2.0" || info.ChecksumURL == "" {
		t.Fatalf("unexpected info: %+v", info)
	}

	// Already up-to-date
	same, err := checkLatestFrom(context.Background(), srv.URL+"/latest", "0.2.0", "")
	if err != nil || same.HasUpdate {
		t.Fatalf("expected up-to-date, got %+v err=%v", same, err)
	}

	// 2. Download & verify valid EXE + SHA-256
	dir := t.TempDir()
	staged, err := DownloadUpdate(context.Background(), info, dir, "", nil)
	if err != nil {
		t.Fatalf("DownloadUpdate failed: %v", err)
	}
	if got, err := os.ReadFile(staged); err != nil || !bytes.Equal(got, validExe) {
		t.Fatalf("staged binary mismatch: err=%v len=%d", err, len(got))
	}

	// 3. Reject mismatched SHA-256
	badSumInfo := info
	badSumInfo.ChecksumURL = srv.URL + "/BADSUMS.txt"
	if _, err := DownloadUpdate(context.Background(), badSumInfo, t.TempDir(), "", nil); err == nil {
		t.Fatal("expected error for mismatched SHA-256")
	}

	// 4. Reject non-PE payload
	badPEInfo := info
	badPEInfo.AssetURL = srv.URL + "/bad.exe"
	badPEInfo.ChecksumURL = ""
	if _, err := DownloadUpdate(context.Background(), badPEInfo, t.TempDir(), "", nil); err == nil {
		t.Fatal("expected error for non-PE file")
	}

	// 5. In-place atomic replace and cleanup
	curExe := filepath.Join(dir, "Daily Tools.exe")
	if err := os.WriteFile(curExe, []byte("MZ-OLD"), 0o700); err != nil {
		t.Fatal(err)
	}
	launched := ""
	if err := applyUpdate(curExe, staged, func(path string) error {
		launched = path
		return nil
	}); err != nil {
		t.Fatalf("applyUpdate failed: %v", err)
	}
	if launched != curExe {
		t.Fatalf("expected relaunch of %q, got %q", curExe, launched)
	}
	if got, _ := os.ReadFile(curExe); !bytes.Equal(got, validExe) {
		t.Fatal("current exe was not replaced with new binary")
	}
	if _, err := os.Stat(curExe + ".old"); err != nil {
		t.Fatal("expected .old backup before cleanup")
	}
	cleanupAt(curExe)
	if _, err := os.Stat(curExe + ".old"); !os.IsNotExist(err) {
		t.Fatal("expected .old backup to be removed by cleanupAt")
	}
}
