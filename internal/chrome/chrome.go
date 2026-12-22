// Package chrome reads the Copilot session already signed in to the user's own Google Chrome
// (macOS only). It never signs in and never reads a refresh token: only cookies named `token`.
// No error, log line or command argument carries a cookie value or the Keychain password.
package chrome

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/shared"
)

// Query runs one read-only SQL statement against the SQLite database at uri and returns its rows
// as sqlite3's `-json` output (empty for no rows). A failure carries sqlite3's stderr.
type Query func(ctx context.Context, uri, sql string) ([]byte, error)

// Password returns the "Chrome Safe Storage" Keychain password.
type Password func(ctx context.Context) (string, error)

// ErrNoSession means no Chrome profile holds an unexpired session for the requested hosts.
var ErrNoSession = errors.New("no signed-in Copilot session in Google Chrome")

// MinLife is the least time a token must have left to be used at all.
const MinLife = 30 * time.Second

// Reader finds the live Copilot session among the user's Chrome profiles.
type Reader struct {
	goos        string
	userDataDir string
	query       Query
	key         func() ([]byte, error)
}

// New returns a Reader over userDataDir. The cookie key is derived on first use and kept, success
// or failure, for the life of the Reader: at most one Keychain prompt, never a prompt loop.
func New(goos, userDataDir string, query Query, password Password) *Reader {
	return &Reader{
		goos:        goos,
		userDataDir: userDataDir,
		query:       query,
		key:         sync.OnceValues(func() ([]byte, error) { return deriveKey(password) }),
	}
}

// Token returns the unexpired `token` cookie with the newest `iat` across all profiles, among
// cookies that apply to one of hosts. A newer sign-in kills the older one, so only the newest is
// live.
func (r *Reader) Token(ctx context.Context, hosts []string) (string, error) {
	if r.goos != "darwin" {
		return "", shared.Expectedf("reading the Copilot session from Google Chrome is supported on macOS only (this is %s)", r.goos)
	}
	databases, err := r.databases()
	if err != nil {
		return "", err
	}
	statement := cookieSQL(hosts)
	best := ""
	var bestIssuedAt float64
	// One unreadable profile must not hide a session in another; its error surfaces only when no
	// profile yields one.
	var failure error
	for _, database := range databases {
		rows, err := r.rows(ctx, database, statement)
		if err != nil {
			failure = err
			continue
		}
		for _, row := range rows {
			token, err := r.value(row)
			if err != nil {
				failure = err
				continue
			}
			expiresAt, ok := shared.JWTClaim(token, "timestamp").(float64)
			if !ok || time.Until(time.UnixMilli(int64(expiresAt))) <= MinLife {
				continue
			}
			issuedAt, _ := shared.JWTClaim(token, "iat").(float64)
			if best == "" || issuedAt > bestIssuedAt {
				best, bestIssuedAt = token, issuedAt
			}
		}
	}
	if best != "" {
		return best, nil
	}
	if failure != nil {
		return "", failure
	}
	return "", ErrNoSession
}

// databases lists the cookie database of every Default / "Profile *" directory.
func (r *Reader) databases() ([]string, error) {
	entries, err := os.ReadDir(r.userDataDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, accessError(err)
	}
	var databases []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || (name != "Default" && !strings.HasPrefix(name, "Profile ")) {
			continue
		}
		// Newer Chrome keeps the database under Network/; a leftover Cookies beside it is stale.
		for _, relative := range []string{filepath.Join("Network", "Cookies"), "Cookies"} {
			path := filepath.Join(r.userDataDir, name, relative)
			_, err := os.Stat(path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, accessError(err)
			}
			databases = append(databases, path)
			break
		}
	}
	return databases, nil
}

type cookieRow struct {
	Version   int    `json:"version"`
	Host      string `json:"host_key"`
	Value     string `json:"value"`
	Encrypted string `json:"encrypted"`
}

// cookieSQL selects the `token` cookies a browser would send to one of hosts: the exact host, or a
// leading-dot domain of it.
func cookieSQL(hosts []string) string {
	var domains []string
	for _, host := range hosts {
		domains = append(domains, quote(host))
		for suffix, more := host, true; more; _, suffix, more = strings.Cut(suffix, ".") {
			domains = append(domains, quote("."+suffix))
		}
	}
	return "SELECT CAST((SELECT value FROM meta WHERE key='version') AS INTEGER) AS version, host_key, value, " +
		"hex(encrypted_value) AS encrypted FROM cookies WHERE name='token' AND host_key IN (" + strings.Join(domains, ",") + ")"
}

func quote(text string) string { return "'" + strings.ReplaceAll(text, "'", "''") + "'" }

func (r *Reader) rows(ctx context.Context, database, statement string) ([]cookieRow, error) {
	// immutable=1: a running Chrome holds a lock on the file.
	uri := "file:" + (&url.URL{Path: database}).EscapedPath() + "?immutable=1"
	output, err := r.query(ctx, uri, statement)
	// immutable also means a read can land mid-write and look corrupt; a second read settles it.
	if err != nil && containsAny(err.Error(), "malformed", "corrupt", "not a database") {
		output, err = r.query(ctx, uri, statement)
	}
	if err != nil {
		return nil, accessError(err)
	}
	if len(bytes.TrimSpace(output)) == 0 {
		return nil, nil
	}
	var rows []cookieRow
	if err := json.Unmarshal(output, &rows); err != nil {
		return nil, fmt.Errorf("decode sqlite3 output for %s: %w", database, err)
	}
	return rows, nil
}

// accessError turns macOS privacy refusals into the one thing that fixes them.
func accessError(err error) error {
	if errors.Is(err, fs.ErrPermission) || containsAny(err.Error(), "operation not permitted", "permission denied", "authorization denied", "unable to open database") {
		return shared.Expectedf("macOS refused reading Chrome's files (%v): give Full Disk Access to the app that runs this process (for example your terminal) in System Settings > Privacy & Security, then restart it", err)
	}
	return fmt.Errorf("read Chrome's cookies: %w", err)
}

func containsAny(text string, needles ...string) bool {
	lower := strings.ToLower(text)
	for _, needle := range needles {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}
