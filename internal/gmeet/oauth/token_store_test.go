package oauth_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TheAngryPit/meetcrawl/internal/gmeet/oauth"
	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
)

type memKeyring map[string]string

func (m memKeyring) Get(service, account string) (string, error) {
	v, ok := m[service+"/"+account]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return v, nil
}

func (m memKeyring) Set(service, account, password string) error {
	m[service+"/"+account] = password
	return nil
}

func TestTokenStoreFileRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "token.json")
	store := oauth.TokenStore{FilePath: path, KeyringEnabled: false}
	tok := &oauth2.Token{
		AccessToken: "synthetic-access",
		TokenType:   "Bearer",
		Expiry:      time.Now().UTC().Add(time.Hour),
	}
	storage, err := store.Save(tok)
	if err != nil {
		t.Fatal(err)
	}
	if storage != "file" {
		t.Fatalf("storage = %q, want file", storage)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("token mode = %o, want 0600", info.Mode().Perm())
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.AccessToken != tok.AccessToken {
		t.Fatalf("AccessToken = %q", loaded.AccessToken)
	}
}

func TestTokenStoreKeychainSuccessRemovesFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "token.json")
	if err := os.WriteFile(path, []byte(`{"access_token":"stale"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	kr := memKeyring{}
	store := oauth.TokenStore{FilePath: path, KeyringEnabled: true, Keyring: kr}
	tok := &oauth2.Token{AccessToken: "fresh", TokenType: "Bearer"}
	storage, err := store.Save(tok)
	if err != nil {
		t.Fatal(err)
	}
	if storage != "keychain" {
		t.Fatalf("storage = %q, want keychain", storage)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("token file still present after keychain save: %v", err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.AccessToken != "fresh" {
		t.Fatalf("Load() after a keychain save = %v, %v, want the saved token", loaded, err)
	}
}

func TestTokenStoreMissingToken(t *testing.T) {
	t.Parallel()
	store := oauth.TokenStore{FilePath: filepath.Join(t.TempDir(), "missing.json"), KeyringEnabled: false}
	if _, err := store.Load(); err == nil {
		t.Fatal("expected error for missing token")
	}
}

type failedWriteKeyring struct {
	raw    string
	getErr error
}

func (k failedWriteKeyring) Get(string, string) (string, error) { return k.raw, k.getErr }
func (failedWriteKeyring) Set(string, string, string) error {
	return errors.New("synthetic secret from keychain")
}

func TestTokenStoreRejectsFallbackWhenOldKeychainTokenRemains(t *testing.T) {
	t.Parallel()
	for _, existingFile := range []bool{false, true} {
		t.Run(fmt.Sprintf("existing_file_%t", existingFile), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "token.json")
			if existingFile {
				if err := os.WriteFile(path, []byte("synthetic-file"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			keyring := failedWriteKeyring{raw: `{"access_token":"synthetic-old"}`}
			store := oauth.TokenStore{FilePath: path, KeyringEnabled: true, Keyring: keyring}
			storage, err := store.Save(&oauth2.Token{AccessToken: "synthetic-new"})
			if err == nil || storage != "" || !strings.Contains(err.Error(), "keychain") || strings.Contains(err.Error(), "synthetic") {
				t.Fatalf("Save() = %q, %v, want sanitized keychain error", storage, err)
			}
			data, readErr := os.ReadFile(path)
			if existingFile && (readErr != nil || string(data) != "synthetic-file") {
				t.Fatalf("existing file changed: %q, %v", data, readErr)
			}
			if !existingFile && !errors.Is(readErr, os.ErrNotExist) {
				t.Fatalf("unexpected fallback file: %v", readErr)
			}
		})
	}
}

func TestTokenStoreUsesFileWhenKeychainHasNoReadableToken(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		keyring failedWriteKeyring
	}{
		{"missing", failedWriteKeyring{getErr: keyring.ErrNotFound}},
		{"unavailable", failedWriteKeyring{getErr: errors.New("synthetic unavailable")}},
		{"empty", failedWriteKeyring{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := oauth.TokenStore{FilePath: filepath.Join(t.TempDir(), "token.json"), KeyringEnabled: true, Keyring: test.keyring}
			storage, err := store.Save(&oauth2.Token{AccessToken: "synthetic-new"})
			if err != nil || storage != "file" {
				t.Fatalf("Save() = %q, %v, want file", storage, err)
			}
			token, err := store.Load()
			if err != nil || token.AccessToken != "synthetic-new" {
				t.Fatalf("Load() = %v, %v, want synthetic token", token, err)
			}
		})
	}
}

type deniedKeyring struct{ memKeyring }

func (deniedKeyring) Get(string, string) (string, error) { return "", errors.New("access denied") }

func TestTokenStoreReportsUnreadableKeychainOnlyWithoutAFile(t *testing.T) {
	t.Parallel()
	missingFile := filepath.Join(t.TempDir(), "missing.json")

	denied := oauth.TokenStore{FilePath: missingFile, KeyringEnabled: true, Keyring: deniedKeyring{}}
	_, err := denied.Load()
	if err == nil || errors.Is(err, oauth.ErrTokenNotFound) {
		t.Fatalf("Load() with a denied keychain and no file = %v, want the keychain error", err)
	}

	absent := oauth.TokenStore{FilePath: missingFile, KeyringEnabled: true, Keyring: memKeyring{}}
	if _, err := absent.Load(); !errors.Is(err, oauth.ErrTokenNotFound) {
		t.Fatalf("Load() with an empty keychain and no file = %v, want ErrTokenNotFound", err)
	}

	file := filepath.Join(t.TempDir(), "token.json")
	if err := os.WriteFile(file, []byte(`{"access_token":"from-file","token_type":"Bearer"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fallback := oauth.TokenStore{FilePath: file, KeyringEnabled: true, Keyring: deniedKeyring{}}
	tok, err := fallback.Load()
	if err != nil || tok.AccessToken != "from-file" {
		t.Fatalf("Load() with a denied keychain and a token file = %v, %v, want the file token", tok, err)
	}
}

func TestTokenStoreRefusesAmbiguousLoginAfterKeychainRecovers(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "token.json")
	store := oauth.TokenStore{FilePath: path, KeyringEnabled: true, Keyring: failedWriteKeyring{getErr: errors.New("temporarily unavailable")}}
	if storage, err := store.Save(&oauth2.Token{AccessToken: "synthetic-new"}); err != nil || storage != "file" {
		t.Fatalf("Save() = %q, %v", storage, err)
	}
	store.Keyring = failedWriteKeyring{raw: `{"access_token":"synthetic-old"}`}
	if tok, err := store.Load(); tok != nil || err == nil || errors.Is(err, oauth.ErrTokenNotFound) || strings.Contains(err.Error(), "synthetic") {
		t.Fatalf("Load() = %v, %v, want a sanitized conflict error", tok, err)
	}
	store.Keyring = memKeyring{}
	if _, err := store.Save(&oauth2.Token{AccessToken: "reauthorized"}); err != nil {
		t.Fatal(err)
	}
	if tok, err := store.Load(); err != nil || tok.AccessToken != "reauthorized" {
		t.Fatalf("Load() after reauthorization = %v, %v", tok, err)
	}
}

func TestNamedGoogleProfilesAreIsolated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token.json")
	if err := os.WriteFile(path, []byte(`{"access_token":"synthetic-file"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	kr := memKeyring{"gmeetcrawl/oauth-token": `{"access_token":"synthetic-default"}`}
	t.Setenv("MEETCRAWL_GOOGLE_PROFILE", "alpha")
	alpha := oauth.DefaultTokenStore(path)
	alpha.Keyring = kr
	if _, err := alpha.Load(); !errors.Is(err, oauth.ErrTokenNotFound) {
		t.Fatalf("new profile Load() = %v, want token not found", err)
	}
	if storage, err := alpha.Save(&oauth2.Token{AccessToken: "synthetic-alpha"}); err != nil || storage != "keychain" {
		t.Fatalf("alpha Save() = %q, %v", storage, err)
	}
	t.Setenv("MEETCRAWL_GOOGLE_PROFILE", "beta")
	beta := oauth.DefaultTokenStore(path)
	beta.Keyring = kr
	if _, err := beta.Load(); !errors.Is(err, oauth.ErrTokenNotFound) {
		t.Fatalf("other profile Load() = %v, want token not found", err)
	}
	if _, err := beta.Save(&oauth2.Token{AccessToken: "synthetic-beta"}); err != nil {
		t.Fatal(err)
	}
	for store, want := range map[*oauth.TokenStore]string{&alpha: "synthetic-alpha", &beta: "synthetic-beta"} {
		tok, err := store.Load()
		if err != nil || tok.AccessToken != want {
			t.Fatalf("Load() = %v, %v, want %s", tok, err, want)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != `{"access_token":"synthetic-file"}` || kr["gmeetcrawl/oauth-token"] != `{"access_token":"synthetic-default"}` {
		t.Fatalf("default credentials changed: %v", err)
	}
}

func TestNamedGoogleProfilesFailClosed(t *testing.T) {
	for _, profile := range []string{"", "Beta", "a/b", "ümlaut", strings.Repeat("a", 49)} {
		t.Setenv("MEETCRAWL_GOOGLE_PROFILE", profile)
		path := filepath.Join(t.TempDir(), "token.json")
		store := oauth.DefaultTokenStore(path)
		store.Keyring = memKeyring{}
		if _, err := store.Load(); err == nil || errors.Is(err, oauth.ErrTokenNotFound) {
			t.Fatalf("profile %q Load() = %v, want invalid profile", profile, err)
		}
		if _, err := store.Save(&oauth2.Token{AccessToken: "synthetic"}); err == nil {
			t.Fatalf("profile %q Save() succeeded", profile)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("profile %q wrote a token file: %v", profile, err)
		}
	}
	t.Setenv("MEETCRAWL_GOOGLE_PROFILE", "beta")
	path := filepath.Join(t.TempDir(), "token.json")
	store := oauth.DefaultTokenStore(path)
	store.Keyring = failedWriteKeyring{getErr: keyring.ErrNotFound}
	if _, err := store.Save(&oauth2.Token{AccessToken: "synthetic"}); err == nil || strings.Contains(err.Error(), "synthetic") {
		t.Fatalf("unavailable keychain Save() = %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unavailable keychain wrote a token file: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"access_token":"synthetic-file"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store.Keyring = deniedKeyring{}
	if tok, err := store.Load(); tok != nil || err == nil || errors.Is(err, oauth.ErrTokenNotFound) {
		t.Fatalf("denied keychain Load() = %v, %v, want keychain error", tok, err)
	}
	store.KeyringEnabled = false
	if _, err := store.Load(); err == nil {
		t.Fatal("disabled keychain Load() succeeded")
	}
	if _, err := store.Save(&oauth2.Token{AccessToken: "synthetic"}); err == nil {
		t.Fatal("disabled keychain Save() succeeded")
	}
}
