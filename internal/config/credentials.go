package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/zalando/go-keyring"
)

var ErrCredentialNotFound = errors.New("credential not found")

var ErrLegacyCredential = errors.New("legacy plaintext credential found; structured credential payload is required; run slick auth login to replace it")

type CredentialPayload struct {
	AccessToken  string     `json:"access_token"`
	RefreshToken string     `json:"refresh_token,omitempty"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	ClientID     string     `json:"client_id,omitempty"`
}

func EncodeCredential(payload CredentialPayload) (string, error) {
	if strings.TrimSpace(payload.AccessToken) == "" {
		return "", errors.New("access_token is required")
	}
	raw, err := json.Marshal(payload) // #nosec G117 -- The credential store needs the token. Workspace config stores only its reference.
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func DecodeCredential(secret string) (CredentialPayload, error) {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return CredentialPayload{}, errors.New("structured credential payload is required")
	}
	if !strings.HasPrefix(secret, "{") {
		if strings.HasPrefix(secret, "xox") {
			return CredentialPayload{}, ErrLegacyCredential
		}
		return CredentialPayload{}, errors.New("structured credential payload is required")
	}
	var payload CredentialPayload
	if err := json.Unmarshal([]byte(secret), &payload); err != nil {
		return CredentialPayload{}, err
	}
	if strings.TrimSpace(payload.AccessToken) == "" {
		return CredentialPayload{}, errors.New("access_token is required")
	}
	return payload, nil
}

type CredentialStore interface {
	Set(service, user, secret string) error
	Get(service, user string) (string, error)
	Delete(service, user string) error
}

type KeyringCredentialStore struct{}

func NewKeyringCredentialStore() KeyringCredentialStore {
	return KeyringCredentialStore{}
}

func (KeyringCredentialStore) Set(service, user, secret string) error {
	if err := keyring.Set(service, user, secret); err != nil {
		return fmt.Errorf("keyring set %s/%s: %w", service, user, err)
	}
	return nil
}

func (KeyringCredentialStore) Get(service, user string) (string, error) {
	secret, err := keyring.Get(service, user)
	if err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return "", ErrCredentialNotFound
		}
		return "", fmt.Errorf("keyring get %s/%s: %w", service, user, err)
	}
	return secret, nil
}

func (KeyringCredentialStore) Delete(service, user string) error {
	if err := keyring.Delete(service, user); err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return ErrCredentialNotFound
		}
		return fmt.Errorf("keyring delete %s/%s: %w", service, user, err)
	}
	return nil
}

type MemoryCredentialStore struct {
	mu      sync.Mutex
	secrets map[string]string
}

func NewMemoryCredentialStore() *MemoryCredentialStore {
	return &MemoryCredentialStore{secrets: make(map[string]string)}
}

func (s *MemoryCredentialStore) Set(service, user, secret string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.secrets[service+"\x00"+user] = secret
	return nil
}

func (s *MemoryCredentialStore) Get(service, user string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	secret, ok := s.secrets[service+"\x00"+user]
	if !ok {
		return "", ErrCredentialNotFound
	}
	return secret, nil
}

func (s *MemoryCredentialStore) Delete(service, user string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := service + "\x00" + user
	if _, ok := s.secrets[key]; !ok {
		return ErrCredentialNotFound
	}
	delete(s.secrets, key)
	return nil
}
