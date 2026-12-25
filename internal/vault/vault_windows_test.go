package vault

import (
	"bytes"
	"dailytools/internal/totp"
	"os"
	"path/filepath"
	"testing"
)

func TestPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.vault")
	s := &Store{path: path}
	other := &Store{path: path}
	if _, err := s.Load(); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Load(); err != nil {
		t.Fatal(err)
	}
	a, err := totp.Parse("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ")
	if err != nil {
		t.Fatal(err)
	}
	a.Name = "示例账户 Demo only"
	if err = s.Save([]totp.Account{a}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte(a.Name)) || bytes.Contains(data, a.Key) {
		t.Fatal("ciphertext")
	}
	if other.Save(nil) == nil {
		t.Fatal("stale write")
	}
	accounts, err := other.Load()
	if err != nil || len(accounts) != 1 || accounts[0].Name != a.Name || !bytes.Equal(a.Key, accounts[0].Key) {
		t.Fatal("load", err)
	}
	if err = other.Save(nil); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Load(); err != nil || len(got) != 0 {
		t.Fatal("delete")
	}
	if err = os.WriteFile(path, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Load(); err == nil || s.Save(nil) == nil {
		t.Fatal("corrupt file must block writes")
	}
}
