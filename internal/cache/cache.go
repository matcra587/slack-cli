// Package cache stores cheap Slack metadata as per-profile JSON files.
package cache

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	xfilepath "github.com/gechr/x/filepath"
)

const DefaultTTL = 24 * time.Hour

// A zero Scope disables cache access when the credential owner is ambiguous.
type Scope struct {
	Name  string
	Owner string
}

type Entry struct {
	Owner     string          `json:"owner,omitempty"`
	Profile   string          `json:"profile"`
	Resource  string          `json:"resource"`
	FetchedAt time.Time       `json:"fetched_at"`
	Data      json.RawMessage `json:"data"`
}

func Path(profile, resource string) (string, error) {
	root, err := Root()
	if err != nil {
		return "", err
	}
	path := filepath.Join(root, sanitize(profile), sanitize(resource)+".json")
	if !xfilepath.IsWithin(root, path) {
		return "", fmt.Errorf("cache path escaped root")
	}
	return path, nil
}

func Root() (string, error) {
	// Slick uses the XDG cache layout on every platform.
	dir := os.Getenv("XDG_CACHE_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".cache")
	}
	return filepath.Join(dir, "slick"), nil
}

func Read(profile, resource string, ttl time.Duration) (Entry, bool, bool, error) {
	return Scope{Name: profile}.Read(resource, ttl)
}

func (scope Scope) Read(resource string, ttl time.Duration) (entry Entry, ok, stale bool, err error) {
	if scope.Name == "" {
		return Entry{}, false, false, nil
	}
	profile := scope.Name
	path, err := Path(profile, resource)
	if err != nil {
		return Entry{}, false, false, err
	}
	dir, err := openProfile(profile, false)
	if errors.Is(err, os.ErrNotExist) {
		return Entry{}, false, false, nil
	}
	if err != nil {
		return Entry{}, false, false, err
	}
	defer func() { _ = dir.Close() }()
	body, err := dir.ReadFile(filepath.Base(path))
	if err != nil {
		if os.IsNotExist(err) {
			return Entry{}, false, false, nil
		}
		return Entry{}, false, false, fmt.Errorf("read cache %s: %w", path, err)
	}
	if err := json.Unmarshal(body, &entry); err != nil {
		return Entry{}, false, false, fmt.Errorf("decode cache %s: %w", path, err)
	}
	if entry.Owner != scope.Owner {
		return Entry{}, false, false, nil
	}
	if entry.Profile != profile || entry.Resource != resource || !validMetadataPayload(resource, entry.Data) {
		return Entry{}, false, false, fmt.Errorf("cache entry does not match the requested metadata resource")
	}
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	return entry, true, time.Since(entry.FetchedAt) > ttl, nil
}

func validMetadataPayload(resource string, data json.RawMessage) bool {
	if resource != "users" && resource != "channels" {
		return true
	}
	var payload map[string]json.RawMessage
	if json.Unmarshal(data, &payload) != nil {
		return false
	}
	var items []struct{ ID string }
	if json.Unmarshal(payload[resource], &items) != nil || items == nil {
		return false
	}
	for _, item := range items {
		if strings.TrimSpace(item.ID) == "" {
			return false
		}
	}
	return true
}

func Write(profile, resource string, data json.RawMessage) (Entry, error) {
	return Scope{Name: profile}.Write(resource, data)
}

func (scope Scope) Write(resource string, data json.RawMessage) (Entry, error) {
	if scope.Name == "" {
		return Entry{}, errors.New("missing cache profile")
	}
	profile := scope.Name
	path, err := Path(profile, resource)
	if err != nil {
		return Entry{}, err
	}
	dir, err := openProfile(profile, true)
	if err != nil {
		return Entry{}, err
	}
	defer func() { _ = dir.Close() }()
	entry := Entry{
		Owner:     scope.Owner,
		Profile:   profile,
		Resource:  resource,
		FetchedAt: time.Now().UTC(),
		Data:      data,
	}
	body, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return Entry{}, err
	}
	tmp := ".cache-" + rand.Text()
	f, err := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Entry{}, err
	}
	defer func() { _ = dir.Remove(tmp) }()
	_, writeErr := f.Write(body)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return Entry{}, err
	}
	if err := dir.Rename(tmp, filepath.Base(path)); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// Pin the directory during cache operations, including bulk removal.
func openProfile(profile string, create bool) (*os.Root, error) {
	path, err := Root()
	if err != nil {
		return nil, err
	}
	if create {
		if err := os.MkdirAll(path, 0o700); err != nil {
			return nil, err
		}
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	name := sanitize(profile)
	if create {
		if err := root.Mkdir(name, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("expected a cache directory for the selected profile")
	}
	dir, err := root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	opened, err := dir.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		_ = dir.Close()
		return nil, errors.New("cache directory changed while opening")
	}
	return dir, nil
}

func Clear(profile, resource string) (bool, error) {
	path, err := Path(profile, resource)
	if err != nil {
		return false, err
	}
	dir, err := openProfile(profile, false)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = dir.Close() }()
	if err := dir.Remove(filepath.Base(path)); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// ClearProfile removes every cache file for the given profile and returns
// the resource names that were removed (file basenames sans .json), in the
// order the directory listed them.
func ClearProfile(profile string) ([]string, error) {
	dir, err := openProfile(profile, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		name := entry.Name()
		if err := dir.Remove(name); err != nil {
			return removed, err
		}
		removed = append(removed, strings.TrimSuffix(name, ".json"))
	}
	return removed, nil
}

func sanitize(name string) string {
	if portableCacheName(name) {
		return name
	}
	// The reserved prefix cannot occur in a portable name. Hash the original
	// bytes rather than replacing characters, so distinct names stay distinct.
	return fmt.Sprintf("~%x", sha256.Sum256([]byte(name)))
}

func portableCacheName(name string) bool {
	if name == "" || len(name) > 200 || strings.HasSuffix(name, ".") {
		return false
	}
	for _, r := range name {
		if r != '.' && r != '_' && r != '-' && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	stem, _, _ := strings.Cut(name, ".")
	stem = strings.ToUpper(stem)
	switch stem {
	case "CON", "PRN", "AUX", "NUL":
		return false
	}
	if len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '1' && stem[3] <= '9' {
		return false
	}
	return true
}
