package appdata

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestManagerMigrateAndRestore(t *testing.T) {
	root := t.TempDir()
	defDir := filepath.Join(root, "default")
	customDir := filepath.Join(root, "custom-data")
	m := NewManager(defDir)

	if m.DataDir() != defDir || m.IsCustomDir() {
		t.Fatalf("expected default dir %q, got %q (custom=%v)", defDir, m.DataDir(), m.IsCustomDir())
	}

	writeTestFile(t, filepath.Join(defDir, VaultFileName), "cipher-vault-v1")
	writeTestFile(t, filepath.Join(defDir, ChatGPTVaultFileName), "cipher-chatgpt-v1")
	writeTestFile(t, filepath.Join(defDir, GeoIPDirName, geoIPCityFile), "city-bytes")
	writeTestFile(t, filepath.Join(defDir, GeoIPDirName, geoIPASNFile), "asn-bytes")
	writeTestFile(t, filepath.Join(defDir, BinDirName, XrayFileName), "MZ-xray-binary")

	rep, err := m.Migrate(customDir)
	if err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	if !rep.MovedVault || !rep.MovedChatGPTVault || len(rep.MovedGeoIP) != 2 || !rep.MovedXray {
		t.Fatalf("unexpected report: %+v", rep)
	}
	if m.DataDir() != customDir || !m.IsCustomDir() {
		t.Fatalf("expected custom dir %q, got %q", customDir, m.DataDir())
	}
	if !regularFileExists(filepath.Join(customDir, VaultFileName)) {
		t.Fatal("vault not moved to customDir")
	}
	if regularFileExists(filepath.Join(defDir, VaultFileName)) {
		t.Fatal("old vault should be removed after migration")
	}
	if !regularFileExists(filepath.Join(customDir, ChatGPTVaultFileName)) {
		t.Fatal("chatgpt vault not moved to customDir")
	}
	if regularFileExists(filepath.Join(defDir, ChatGPTVaultFileName)) {
		t.Fatal("old chatgpt vault should be removed after migration")
	}
	if !regularFileExists(filepath.Join(customDir, GeoIPDirName, geoIPCityFile)) ||
		!regularFileExists(filepath.Join(customDir, GeoIPDirName, geoIPASNFile)) {
		t.Fatal("geoip files not moved to customDir")
	}
	if !regularFileExists(filepath.Join(customDir, BinDirName, XrayFileName)) {
		t.Fatal("xray.exe not moved to customDir")
	}
	if regularFileExists(filepath.Join(defDir, BinDirName, XrayFileName)) {
		t.Fatal("old xray.exe should be removed after migration")
	}
	if !regularFileExists(m.BootstrapConfigPath()) {
		t.Fatal("bootstrap config.json should remain in defaultDir")
	}

	// Restore back to default directory.
	rep2, err := m.Migrate(defDir)
	if err != nil {
		t.Fatalf("Restore Migrate failed: %v", err)
	}
	if !rep2.MovedVault || !rep2.MovedChatGPTVault || len(rep2.MovedGeoIP) != 2 || !rep2.MovedXray {
		t.Fatalf("unexpected restore report: %+v", rep2)
	}
	if m.DataDir() != defDir || m.IsCustomDir() {
		t.Fatalf("expected restored default dir, got %q (custom=%v)", m.DataDir(), m.IsCustomDir())
	}
	if !regularFileExists(filepath.Join(defDir, VaultFileName)) ||
		!regularFileExists(filepath.Join(defDir, ChatGPTVaultFileName)) ||
		!regularFileExists(filepath.Join(defDir, BinDirName, XrayFileName)) {
		t.Fatal("vault, chatgpt vault, or xray.exe not restored to defaultDir")
	}
}

func TestManagerMigrateRejectsConflictsAndNesting(t *testing.T) {
	root := t.TempDir()
	defDir := filepath.Join(root, "default")
	m := NewManager(defDir)

	// Same path
	if _, err := m.Migrate(defDir); err == nil {
		t.Fatal("expected error migrating to same directory")
	}
	// Nested child
	if _, err := m.Migrate(filepath.Join(defDir, "sub")); err == nil {
		t.Fatal("expected error migrating to subdirectory")
	}
	// Parent
	if _, err := m.Migrate(root); err == nil {
		t.Fatal("expected error migrating to parent directory")
	}

	// Conflicting vault in target
	target := filepath.Join(root, "other")
	writeTestFile(t, filepath.Join(defDir, VaultFileName), "vault-A")
	writeTestFile(t, filepath.Join(target, VaultFileName), "vault-B")
	if _, err := m.Migrate(target); err == nil {
		t.Fatal("expected error when target has different accounts.vault")
	}
	if m.DataDir() != defDir {
		t.Fatal("data dir should remain unchanged on conflict")
	}
	// Both files untouched
	if b, _ := os.ReadFile(filepath.Join(target, VaultFileName)); string(b) != "vault-B" {
		t.Fatalf("target vault was modified: %q", string(b))
	}

	// Conflicting chatgpt.vault in target
	gptTarget := filepath.Join(root, "other-gpt")
	writeTestFile(t, filepath.Join(defDir, ChatGPTVaultFileName), "gpt-A")
	writeTestFile(t, filepath.Join(gptTarget, ChatGPTVaultFileName), "gpt-B")
	if _, err := m.Migrate(gptTarget); err == nil {
		t.Fatal("expected error when target has different chatgpt.vault")
	}
	if m.DataDir() != defDir {
		t.Fatal("data dir should remain unchanged on chatgpt vault conflict")
	}
	if b, _ := os.ReadFile(filepath.Join(gptTarget, ChatGPTVaultFileName)); string(b) != "gpt-B" {
		t.Fatalf("target chatgpt vault was modified: %q", string(b))
	}
}
