package chrome

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1" //nolint:gosec // Chrome's fixed key derivation
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	testPassword = "synthetic-password"
	prodHost     = "copilot.example.com"
)

func jwt(issuedAt int, life time.Duration) string {
	claims, _ := json.Marshal(map[string]any{"iat": issuedAt, "timestamp": time.Now().Add(life).UnixMilli()})
	return "h." + base64.RawURLEncoding.EncodeToString(claims) + ".s"
}

// encrypt builds a v10 cookie the way Chrome does; hashHost "" omits the version-24 host hash.
func encrypt(t *testing.T, value, hashHost string) string {
	t.Helper()
	plain := []byte(value)
	if hashHost != "" {
		hash := sha256.Sum256([]byte(hashHost))
		plain = append(hash[:], plain...)
	}
	padding := aes.BlockSize - len(plain)%aes.BlockSize
	return seal(t, append(plain, bytes.Repeat([]byte{byte(padding)}, padding)...))
}

// seal encrypts already-padded blocks and hex-encodes them with the v10 prefix.
func seal(t *testing.T, blocks []byte) string {
	t.Helper()
	key, err := pbkdf2.Key(sha1.New, testPassword, []byte(keySalt), keyIterations, keyLength)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, len(blocks))
	cipher.NewCBCEncrypter(block, bytes.Repeat([]byte{' '}, aes.BlockSize)).CryptBlocks(out, blocks)
	return hex.EncodeToString(append([]byte("v10"), out...))
}

// jar is the fake sqlite3: rows per profile directory, filtered by the statement's host list.
type jar struct {
	t        *testing.T
	dir      string
	profiles map[string][]cookieRow
}

func newJar(t *testing.T) *jar {
	t.Helper()
	return &jar{t: t, dir: t.TempDir(), profiles: map[string][]cookieRow{}}
}

func (j *jar) add(profile string, row cookieRow) {
	j.t.Helper()
	path := filepath.Join(j.dir, profile, "Cookies")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		j.t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		j.t.Fatal(err)
	}
	j.profiles[path] = append(j.profiles[path], row)
}

func (j *jar) query(_ context.Context, uri, sql string) ([]byte, error) {
	parsed, err := url.Parse(uri)
	if err != nil || parsed.RawQuery != "immutable=1" {
		j.t.Errorf("uri = %q, want an immutable file URI", uri)
		return nil, err
	}
	var rows []cookieRow
	for _, row := range j.profiles[parsed.Path] {
		if strings.Contains(sql, "'"+row.Host+"'") {
			rows = append(rows, row)
		}
	}
	if rows == nil {
		return nil, nil
	}
	return json.Marshal(rows)
}

func password(context.Context) (string, error) { return testPassword, nil }

func read(t *testing.T, j *jar, hosts ...string) (string, error) {
	t.Helper()
	return New("darwin", j.dir, j.query, password).Token(t.Context(), hosts)
}

func row(t *testing.T, host, token string) cookieRow {
	t.Helper()
	return cookieRow{Version: 24, Host: host, Encrypted: encrypt(t, token, host)}
}

func TestTokenDecryptsWithAndWithoutTheHostHash(t *testing.T) {
	token := jwt(1, time.Hour)
	for name, cookie := range map[string]cookieRow{
		"version 24": {Version: 24, Host: prodHost, Encrypted: encrypt(t, token, prodHost)},
		"version 23": {Version: 23, Host: prodHost, Encrypted: encrypt(t, token, "")},
		"plain text": {Version: 24, Host: prodHost, Value: token},
	} {
		j := newJar(t)
		j.add("Default", cookie)
		if got, err := read(t, j, prodHost); err != nil || got != token {
			t.Errorf("%s: token matched = %v, err = %v", name, got == token, err)
		}
	}
}

func TestTokenRejectsCookiesItCannotTrust(t *testing.T) {
	token := jwt(1, time.Hour)
	for name, c := range map[string]struct {
		cookie cookieRow
		want   string
	}{
		"wrong host hash": {cookieRow{Version: 24, Host: prodHost, Encrypted: encrypt(t, token, "other.example.com")}, "host hash mismatch"},
		"bad padding":     {cookieRow{Version: 24, Host: prodHost, Encrypted: seal(t, make([]byte, 32))}, "bad padding"},
		"unknown prefix":  {cookieRow{Version: 24, Host: prodHost, Encrypted: hex.EncodeToString([]byte("v20abcdefghijklmnop"))}, `unsupported encryption prefix "v20"`},
	} {
		j := newJar(t)
		j.add("Default", c.cookie)
		if _, err := read(t, j, prodHost); err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), token) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
}

func TestTokenPicksTheNewestSignInAcrossProfiles(t *testing.T) {
	newest := jwt(300, time.Hour)
	j := newJar(t)
	j.add("Default", row(t, prodHost, jwt(100, time.Hour)))
	j.add("Profile 2", row(t, prodHost, newest))
	j.add("Profile 3", row(t, prodHost, jwt(200, 2*time.Hour)))
	j.add("Guest Profile", row(t, prodHost, jwt(999, time.Hour))) // not a user profile
	if got, err := read(t, j, prodHost); err != nil || got != newest {
		t.Errorf("newest = %v, err = %v", got == newest, err)
	}
}

func TestTokenNeverCrossesEnvHosts(t *testing.T) {
	prod, preProd := jwt(100, time.Hour), jwt(200, time.Hour)
	j := newJar(t)
	j.add("Default", row(t, ".copilot.example.com", prod))
	j.add("Default", row(t, "pre-copilot.example.com", preProd))
	for name, c := range map[string]struct{ host, want string }{
		"prod, leading-dot domain": {prodHost, prod},
		"subdomain of the domain":  {"app.copilot.example.com", prod},
		"pre_prod, exact host":     {"pre-copilot.example.com", preProd},
	} {
		if got, err := read(t, j, c.host); err != nil || got != c.want {
			t.Errorf("%s: matched = %v, err = %v", name, got == c.want, err)
		}
	}
}

func TestTokenIgnoresExpiredAndNearlyExpiredSessions(t *testing.T) {
	j := newJar(t)
	j.add("Default", row(t, prodHost, jwt(100, -time.Hour)))
	j.add("Profile 1", row(t, prodHost, jwt(200, 10*time.Second)))
	if _, err := read(t, j, prodHost); !errors.Is(err, ErrNoSession) {
		t.Errorf("err = %v, want ErrNoSession", err)
	}
}

func TestMissingChromeMeansNoSession(t *testing.T) {
	_, err := New("darwin", filepath.Join(t.TempDir(), "absent"), nil, nil).Token(t.Context(), []string{prodHost})
	if !errors.Is(err, ErrNoSession) {
		t.Errorf("err = %v", err)
	}
}

func TestOnlyMacOSIsSupported(t *testing.T) {
	_, err := New("linux", t.TempDir(), nil, nil).Token(t.Context(), []string{prodHost})
	if err == nil || !strings.Contains(err.Error(), "macOS only") {
		t.Errorf("err = %v", err)
	}
}

func TestPermissionFailuresAskForFullDiskAccess(t *testing.T) {
	for _, message := range []string{"Error: unable to open database", "Operation not permitted", "Error: authorization denied"} {
		j := newJar(t)
		j.add("Default", row(t, prodHost, jwt(1, time.Hour)))
		denied := func(context.Context, string, string) ([]byte, error) { return nil, errors.New(message) }
		_, err := New("darwin", j.dir, denied, password).Token(t.Context(), []string{prodHost})
		if err == nil || !strings.Contains(err.Error(), "Full Disk Access") {
			t.Errorf("%s: err = %v", message, err)
		}
	}
	if err := accessError(&fs.PathError{Op: "open", Path: "x", Err: fs.ErrPermission}); !strings.Contains(err.Error(), "Full Disk Access") {
		t.Errorf("err = %v", err)
	}
}

func TestACorruptReadIsRetriedOnce(t *testing.T) {
	token := jwt(1, time.Hour)
	j := newJar(t)
	j.add("Default", row(t, prodHost, token))
	calls := 0
	flaky := func(ctx context.Context, uri, sql string) ([]byte, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("Error: database disk image is malformed")
		}
		return j.query(ctx, uri, sql)
	}
	got, err := New("darwin", j.dir, flaky, password).Token(t.Context(), []string{prodHost})
	if err != nil || got != token || calls != 2 {
		t.Errorf("matched = %v, err = %v, calls = %d", got == token, err, calls)
	}
}

func TestADeniedKeychainIsReportedAndNeverPromptedAgain(t *testing.T) {
	j := newJar(t)
	j.add("Default", row(t, prodHost, jwt(1, time.Hour)))
	prompts := 0
	reader := New("darwin", j.dir, j.query, func(context.Context) (string, error) {
		prompts++
		return "", errors.New("exit status 128")
	})
	for range 3 {
		if _, err := reader.Token(t.Context(), []string{prodHost}); err == nil || !strings.Contains(err.Error(), "Keychain access denied") {
			t.Errorf("err = %v", err)
		}
	}
	if prompts != 1 {
		t.Errorf("prompts = %d, want 1", prompts)
	}
}
