// Package vault keeps DPAPI-protected local stores per Windows user.
package vault

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"

	"dailytools/internal/appdata"
	"dailytools/internal/chatgpt"
	"dailytools/internal/totp"
	"golang.org/x/sys/windows"
)

type Store struct {
	path     string
	mu       sync.Mutex
	revision [32]byte
	ready    bool
}

// ChatGPTStore keeps one DPAPI-protected ChatGPT account list per Windows user.
type ChatGPTStore struct {
	path     string
	mu       sync.Mutex
	revision [32]byte
	ready    bool
}

func New(path string) *Store {
	return &Store{path: filepath.Clean(path)}
}

func Default() (*Store, error) {
	return New(appdata.VaultPath()), nil
}

func NewChatGPT(path string) *ChatGPTStore {
	return &ChatGPTStore{path: filepath.Clean(path)}
}

func DefaultChatGPT() (*ChatGPTStore, error) {
	return NewChatGPT(appdata.ChatGPTVaultPath()), nil
}

// Path returns the current encrypted vault file path.
func (s *Store) Path() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.path
}

// SetPath switches the vault store to a new file path; call Load/Reload afterwards.
func (s *Store) SetPath(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path = filepath.Clean(path)
	s.ready = false
	s.revision = [32]byte{}
}

// Path returns the current encrypted ChatGPT vault file path.
func (s *ChatGPTStore) Path() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.path
}

// SetPath switches the ChatGPT vault store to a new file path; call Load/Reload afterwards.
func (s *ChatGPTStore) SetPath(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path = filepath.Clean(path)
	s.ready = false
	s.revision = [32]byte{}
}

func protect(data []byte, encrypt bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty data")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	b := unsafe.Slice(out.Data, out.Size)
	defer clear(b)
	return bytes.Clone(b), nil
}

func validate(accounts []totp.Account) error {
	seen := map[string]bool{}
	for _, a := range accounts {
		n := strings.ToLower(strings.TrimSpace(a.Name))
		if !a.Valid() || !totp.ValidName(a.Name) || !totp.ValidTag(a.Tag) || seen[n] {
			return errors.New("invalid account list")
		}
		seen[n] = true
	}
	return nil
}

func read(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err == nil && len(b) == 0 {
		return nil, errors.New("empty vault")
	}
	return b, err
}

func loadEncrypted[T any](path string, check func([]T) error) ([]T, [32]byte, error) {
	var zero [32]byte
	b, err := read(path)
	if err != nil {
		return nil, zero, err
	}
	var items []T
	if b != nil {
		raw, err := protect(b, false)
		if err != nil {
			return nil, zero, err
		}
		defer clear(raw)
		if err = json.Unmarshal(raw, &items); err != nil {
			return nil, zero, err
		}
		if err = check(items); err != nil {
			return nil, zero, err
		}
	}
	return items, sha256.Sum256(b), nil
}

func saveEncrypted[T any](path string, revision [32]byte, items []T, check func([]T) error) ([32]byte, error) {
	var zero [32]byte
	if err := check(items); err != nil {
		return zero, err
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return zero, err
	}
	defer clear(raw)
	b, err := protect(raw, true)
	if err != nil {
		return zero, err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return zero, err
	}
	lockPath, err := windows.UTF16PtrFromString(path + ".lock")
	if err != nil {
		return zero, err
	}
	h, err := windows.CreateFile(lockPath, windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return zero, err
	}
	defer windows.CloseHandle(h)
	old, err := read(path)
	if err != nil {
		return zero, err
	}
	if sha256.Sum256(old) != revision {
		return zero, errors.New("vault changed")
	}
	f, err := os.CreateTemp(dir, ".encrypted-*.tmp")
	if err != nil {
		return zero, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return zero, err
	}
	if closeErr != nil {
		return zero, closeErr
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return zero, err
	}
	return sha256.Sum256(b), nil
}

func (s *Store) Load() ([]totp.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ready = false
	accounts, rev, err := loadEncrypted(s.path, validate)
	if err != nil {
		return nil, err
	}
	s.revision = rev
	s.ready = true
	return accounts, nil
}

// Save writes only ciphertext, and refuses stale views from another instance.
func (s *Store) Save(accounts []totp.Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ready {
		return errors.New("vault unavailable")
	}
	rev, err := saveEncrypted(s.path, s.revision, accounts, validate)
	if err != nil {
		return err
	}
	s.revision = rev
	return nil
}

func (s *ChatGPTStore) Load() ([]chatgpt.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ready = false
	accounts, rev, err := loadEncrypted(s.path, chatgpt.ValidateList)
	if err != nil {
		return nil, err
	}
	s.revision = rev
	s.ready = true
	return accounts, nil
}

// Save writes only DPAPI ciphertext for ChatGPT accounts and refuses stale writes.
func (s *ChatGPTStore) Save(accounts []chatgpt.Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ready {
		return errors.New("vault unavailable")
	}
	rev, err := saveEncrypted(s.path, s.revision, accounts, chatgpt.ValidateList)
	if err != nil {
		return err
	}
	s.revision = rev
	return nil
}
