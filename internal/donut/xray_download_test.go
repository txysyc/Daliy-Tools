package donut

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func buildFakeXrayZip(t *testing.T, name string, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	fw, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDownloadXraySuccessAndValidation(t *testing.T) {
	validPayload := append([]byte("MZ"), bytes.Repeat([]byte("X"), 128)...)
	goodZip := buildFakeXrayZip(t, "nested/xray.exe", validPayload)
	badPEZip := buildFakeXrayZip(t, "xray.exe", []byte("<html>not-an-exe</html>"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/good.zip":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(goodZip)
		case "/badpe.zip":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(badPEZip)
		case "/html":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("not a zip"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 1. Happy path
	target := filepath.Join(t.TempDir(), "bin", "xray.exe")
	var lastMsg string
	saved, err := downloadXrayFrom(context.Background(), target, "", srv.URL+"/good.zip", func(p XrayDownloadProgress) {
		lastMsg = p.Format()
	})
	if err != nil {
		t.Fatalf("downloadXrayFrom good.zip failed: %v", err)
	}
	if saved != target || lastMsg == "" {
		t.Fatalf("unexpected saved=%q lastMsg=%q", saved, lastMsg)
	}
	got, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(got, validPayload) {
		t.Fatalf("extracted xray.exe mismatch: err=%v len=%d", err, len(got))
	}
	if fileExists(target+".zip.tmp") || fileExists(target+".download.tmp") {
		t.Fatal("temp files should be cleaned up")
	}

	// 2. Non-PE payload rejected
	badTarget := filepath.Join(t.TempDir(), "bin", "xray.exe")
	if _, err := downloadXrayFrom(context.Background(), badTarget, "", srv.URL+"/badpe.zip", nil); err == nil {
		t.Fatal("expected error for non-PE xray.exe")
	}
	if fileExists(badTarget) || fileExists(badTarget+".download.tmp") || fileExists(badTarget+".zip.tmp") {
		t.Fatal("bad PE files must not remain on disk")
	}

	// 3. Non-zip payload rejected
	htmlTarget := filepath.Join(t.TempDir(), "bin", "xray.exe")
	if _, err := downloadXrayFrom(context.Background(), htmlTarget, "", srv.URL+"/html", nil); err == nil {
		t.Fatal("expected error for non-zip payload")
	}
	if fileExists(htmlTarget) || fileExists(htmlTarget+".zip.tmp") {
		t.Fatal("invalid zip temp file must not remain on disk")
	}

	// 4. Canceled context cleans up
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := downloadXrayFrom(ctx, filepath.Join(t.TempDir(), "xray.exe"), "", srv.URL+"/good.zip", nil); err == nil {
		t.Fatal("expected error on canceled context")
	}
}
