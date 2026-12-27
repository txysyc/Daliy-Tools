// Package vault keeps one DPAPI-protected account list per Windows user.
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
	"dailytools/internal/totp"
	"golang.org/x/sys/windows"
)

type Store struct {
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
		if !a.Valid() || !totp.ValidName(a.Name) || seen[n] {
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

func (s *Store) Load() ([]totp.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ready = false
	b, err := read(s.path)
	if err != nil {
		return nil, err
	}
	var accounts []totp.Account
	if b != nil {
		raw, err := protect(b, false)
		if err != nil {
			return nil, err
		}
		defer clear(raw)
		if err = json.Unmarshal(raw, &accounts); err != nil {
			return nil, err
		}
		if err = validate(accounts); err != nil {
			return nil, err
		}
	}
	s.revision = sha256.Sum256(b)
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
	if err := validate(accounts); err != nil {
		return err
	}
	raw, err := json.Marshal(accounts)
	if err != nil {
		return err
	}
	defer clear(raw)
	b, err := protect(raw, true)
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lockPath, err := windows.UTF16PtrFromString(s.path + ".lock")
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(lockPath, windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	old, err := read(s.path)
	if err != nil {
		return err
	}
	if sha256.Sum256(old) != s.revision {
		return errors.New("vault changed")
	}
	f, err := os.CreateTemp(dir, ".encrypted-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), s.path); err != nil {
		return err
	}
	s.revision = sha256.Sum256(b)
	return nil
}
