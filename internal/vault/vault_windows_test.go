package vault

import (
	"bytes"
	"dailytools/internal/chatgpt"
	"dailytools/internal/totp"
	"os"
	"path/filepath"
	"slices"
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
	a.Tag = totp.NormalizeTag("chatgpt")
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
	if err != nil || len(accounts) != 1 || accounts[0].Name != a.Name || accounts[0].Tag != "ChatGPT" || !bytes.Equal(a.Key, accounts[0].Key) {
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

func TestChatGPTPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chatgpt.vault")
	s := NewChatGPT(path)
	other := NewChatGPT(path)
	if _, err := s.Load(); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Load(); err != nil {
		t.Fatal(err)
	}
	a := chatgpt.Account{
		ID:       chatgpt.NewID(),
		Username: "fake-demo@example.invalid",
		Password: "FakePassword-2026!",
		Secret:   "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ",
		Groups:   []string{"TEAM1X", "PRO200"},
		Note:     "虚假测试账号",
	}
	if err := s.Save([]chatgpt.Account{a}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte(a.Username)) || bytes.Contains(data, []byte(a.Password)) || bytes.Contains(data, []byte(a.Secret)) {
		t.Fatal("ciphertext must not leak account fields")
	}
	if other.Save(nil) == nil {
		t.Fatal("stale write should fail")
	}
	loaded, err := other.Load()
	if err != nil || len(loaded) != 1 || loaded[0].Username != a.Username || loaded[0].Password != a.Password || loaded[0].Secret != a.Secret || !slices.Equal(loaded[0].Groups, a.Groups) || loaded[0].Note != a.Note {
		t.Fatalf("load mismatch: %+v err=%v", loaded, err)
	}
	if err := other.Save(nil); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Load(); err != nil || len(got) != 0 {
		t.Fatalf("delete mismatch: %+v err=%v", got, err)
	}
	if err := os.WriteFile(path, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); err == nil || s.Save(nil) == nil {
		t.Fatal("corrupt chatgpt vault must block writes")
	}
}
