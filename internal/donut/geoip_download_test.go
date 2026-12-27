package donut

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestInspectAndDownloadGeoIP(t *testing.T) {
	// Locate real local MMDB files so we can serve valid bytes offline via httptest.
	srcDir := ""
	for _, cand := range []string{"geoip", filepath.Join("..", "..", "geoip"), DefaultGeoIPDir()} {
		if fileExists(filepath.Join(cand, GeoIPCityFileName)) && fileExists(filepath.Join(cand, GeoIPASNFileName)) {
			srcDir = cand
			break
		}
	}
	if srcDir == "" {
		t.Skip("local GeoLite2 mmdb files not found")
	}
	asnBytes, err := os.ReadFile(filepath.Join(srcDir, GeoIPASNFileName))
	if err != nil {
		t.Fatal(err)
	}

	targetDir := t.TempDir()
	inv := InspectGeoIP(targetDir)
	if inv.Ready() || len(inv.Missing) != 2 {
		t.Fatalf("expected 2 missing files, got %+v", inv)
	}

	badHits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bad":
			badHits++
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>not a mmdb</html>"))
		case "/asn.mmdb":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(asnBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Pre-populate city so download only needs ASN, verifying fallback from /bad to /asn.mmdb.
	cityBytes, err := os.ReadFile(filepath.Join(srcDir, GeoIPCityFileName))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, GeoIPCityFileName), cityBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	sources := map[string][]string{
		GeoIPCityFileName: {srv.URL + "/bad"},
		GeoIPASNFileName:  {srv.URL + "/bad", srv.URL + "/asn.mmdb"},
	}
	var lastStage string
	err = downloadGeoIPFrom(context.Background(), targetDir, "", false, sources, func(p GeoIPDownloadProgress) {
		lastStage = p.Format()
	})
	if err != nil {
		t.Fatalf("downloadGeoIPFrom failed: %v", err)
	}
	if badHits != 1 {
		t.Fatalf("expected /bad hit once for ASN fallback, got %d", badHits)
	}
	if lastStage == "" {
		t.Fatal("expected progress callback")
	}
	invAfter := InspectGeoIP(targetDir)
	if !invAfter.Ready() || len(invAfter.Missing) != 0 {
		t.Fatalf("expected ready inventory after download, got %+v", invAfter)
	}
	if fileExists(filepath.Join(targetDir, GeoIPASNFileName+".download.tmp")) {
		t.Fatal("temporary download file should be cleaned up")
	}

	// Ensure canceled download cleans up cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := downloadGeoIPFrom(ctx, t.TempDir(), "", true, sources, nil); err == nil {
		t.Fatal("expected error on canceled context")
	}
}

func TestDownloadGeoIPRejectsInvalidFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("not a valid mmdb"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	sources := map[string][]string{
		GeoIPCityFileName: {srv.URL + "/city"},
		GeoIPASNFileName:  {srv.URL + "/asn"},
	}
	if err := downloadGeoIPFrom(context.Background(), dir, "", true, sources, nil); err == nil {
		t.Fatal("expected validation error for non-MMDB payload")
	}
	if fileExists(filepath.Join(dir, GeoIPCityFileName)) || fileExists(filepath.Join(dir, GeoIPCityFileName+".download.tmp")) {
		t.Fatal("invalid file and tmp file must not remain on disk")
	}
}
