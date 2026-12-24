package oauth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
)

const keyringService = "gmeetcrawl"
const keyringAccount = "oauth-token"

// TokenStore persists OAuth tokens outside the archive (keychain or 0600 file).
type TokenStore struct {
	FilePath       string
	KeyringEnabled bool
	Keyring        KeyringBackend
	profile        string
	profileSet     bool
}

// ErrTokenNotFound means no token is stored, as opposed to one that cannot be read.
var ErrTokenNotFound = errors.New("oauth token not found")

func DefaultTokenStore(filePath string) TokenStore {
	profile, set := os.LookupEnv("MEETCRAWL_GOOGLE_PROFILE")
	return TokenStore{FilePath: filePath, KeyringEnabled: true, profile: profile, profileSet: set}
}

func (s TokenStore) profileAccount() (string, error) {
	if !s.profileSet {
		return keyringAccount, nil
	}
	if len(s.profile) < 1 || len(s.profile) > 48 {
		return "", errors.New("invalid MEETCRAWL_GOOGLE_PROFILE: use 1 to 48 lowercase letters, digits or hyphens")
	}
	for _, c := range s.profile {
		if !(c >= 'a' && c <= 'z') && !(c >= '0' && c <= '9') && c != '-' {
			return "", errors.New("invalid MEETCRAWL_GOOGLE_PROFILE: use 1 to 48 lowercase letters, digits or hyphens")
		}
	}
	if !s.KeyringEnabled {
		return "", errors.New("named Google profiles require an available keychain")
	}
	return keyringAccount + "-" + s.profile, nil
}

func (s TokenStore) Load() (*oauth2.Token, error) {
	account, err := s.profileAccount()
	if err != nil {
		return nil, err
	}
	var keychainErr error
	if s.KeyringEnabled {
		raw, err := s.keyring().Get(keyringService, account)
		if err == nil && strings.TrimSpace(raw) != "" {
			if !s.profileSet && strings.TrimSpace(s.FilePath) != "" {
				if _, err := os.Lstat(s.FilePath); !errors.Is(err, os.ErrNotExist) {
					return nil, errors.New("cannot rule out a second Google login in the token file. Check the token path and run meetcrawl auth again with a writable keychain")
				}
			}
			var tok oauth2.Token
			if err := json.Unmarshal([]byte(raw), &tok); err != nil {
				return nil, fmt.Errorf("parse keychain token: %w", err)
			}
			return &tok, nil
		}
		if err != nil && !errors.Is(err, keyring.ErrNotFound) {
			keychainErr = fmt.Errorf("read keychain token: %w", err)
		}
	}
	if s.profileSet {
		if keychainErr != nil {
			return nil, keychainErr
		}
		return nil, ErrTokenNotFound
	}
	// An unreadable keychain is reported only when no token file can stand in for it.
	notFound := func() error {
		if keychainErr != nil {
			return keychainErr
		}
		return ErrTokenNotFound
	}
	if strings.TrimSpace(s.FilePath) == "" {
		return nil, notFound()
	}
	data, err := os.ReadFile(s.FilePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, notFound()
		}
		return nil, fmt.Errorf("read oauth token: %w", err)
	}
	var tok oauth2.Token
	if err := json.Unmarshal(data, &tok); err != nil {
		return nil, fmt.Errorf("parse oauth token: %w", err)
	}
	return &tok, nil
}

func (s TokenStore) Save(tok *oauth2.Token) (string, error) {
	account, err := s.profileAccount()
	if err != nil {
		return "", err
	}
	if tok == nil {
		return "", fmt.Errorf("token is nil")
	}
	payload, err := json.Marshal(tok)
	if err != nil {
		return "", err
	}
	if s.KeyringEnabled {
		if err := s.keyring().Set(keyringService, account, string(payload)); err == nil {
			if !s.profileSet {
				if err := s.removeTokenFile(); err != nil {
					return "", err
				}
			}
			return "keychain", nil
		}
		if s.profileSet {
			return "", errors.New("cannot save named Google login in keychain")
		}
		if old, err := s.keyring().Get(keyringService, account); err == nil && strings.TrimSpace(old) != "" {
			return "", errors.New("cannot save Google login while a keychain token remains. Restore keychain write access and run meetcrawl auth again")
		}
	}
	if strings.TrimSpace(s.FilePath) == "" {
		return "", fmt.Errorf("token_path is required when keychain is unavailable")
	}
	if err := os.MkdirAll(filepath.Dir(s.FilePath), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(s.FilePath, payload, 0o600); err != nil {
		return "", fmt.Errorf("write oauth token: %w", err)
	}
	return "file", nil
}

func (s TokenStore) removeTokenFile() error {
	if strings.TrimSpace(s.FilePath) == "" {
		return nil
	}
	err := os.Remove(s.FilePath)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove stale oauth token file: %w", err)
	}
	return nil
}
