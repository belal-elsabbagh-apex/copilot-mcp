package copilot

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/memo"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/shared"
)

// cachedSession is one switched clinic session. The JSON field names/order are the on-disk format
// other tools read (apex-auth-submit `copilot auth import`): keep them byte-compatible.
type cachedSession struct {
	Scope          string            `json:"scope"`
	ActiveClinicID *int64            `json:"activeClinicId"`
	Token          string            `json:"token"`
	Cookies        map[string]string `json:"cookies"`
	ExpiresAt      float64           `json:"expiresAt"` // ms since epoch, from the JWT
}

// diskCache keeps entries raw: the file is shared, and a rewrite must not drop or reshape another
// tool's entry.
type diskCache struct {
	Version  int                        `json:"version"`
	Sessions map[string]json.RawMessage `json:"sessions"`
}

var (
	cacheMu sync.Mutex // guards mem and serializes disk read-merge-write within this process
	mem     = map[string]cachedSession{}
)

// cachePath: COPILOT_MCP_CACHE, else sessions.json under config.CacheDir.
func cachePath() string {
	if p := os.Getenv("COPILOT_MCP_CACHE"); p != "" {
		return p
	}
	return filepath.Join(config.CacheDir(), "sessions.json")
}

// readDisk treats any read failure (missing, unparseable, wrong version) as an empty cache.
func readDisk() diskCache {
	empty := diskCache{Version: 1, Sessions: map[string]json.RawMessage{}}
	raw, err := os.ReadFile(cachePath())
	if err != nil {
		return empty
	}
	var d diskCache
	if json.Unmarshal(raw, &d) != nil || d.Version != 1 || d.Sessions == nil {
		return empty
	}
	return d
}

// diskEntry decodes key's entry; an unreadable one is absent.
func (d diskCache) entry(key string) (cachedSession, bool) {
	raw, ok := d.Sessions[key]
	if !ok {
		return cachedSession{}, false
	}
	var entry cachedSession
	if json.Unmarshal(raw, &entry) != nil {
		return cachedSession{}, false
	}
	return entry, true
}

// writeDisk replaces the file. No torn file, no shared temp name: write to a unique temp file in
// the same dir (0600), then rename. Best-effort — a cache that can't be persisted must not fail a
// session that was minted, so errors are logged, not returned.
func writeDisk(d diskCache) {
	path := cachePath()
	data, err := shared.MarshalJSON(d)
	if err != nil {
		slog.Warn("session cache: encode failed", "err", err)
		return
	}
	if err := memo.WriteAtomic(filepath.Dir(path), filepath.Base(path), data); err != nil {
		slog.Warn("session cache: write failed", "path", path, "err", err)
	}
}

func heldSession(key string) (cachedSession, bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	entry, ok := mem[key]
	return entry, ok
}

func diskSession(key string) (cachedSession, bool) {
	if !config.DiskCacheEnabled() {
		return cachedSession{}, false
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	return readDisk().entry(key)
}

// remember holds a session in memory.
func remember(key string, entry cachedSession) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	mem[key] = entry
}

// cachePut holds a freshly switched session and persists it. A token with no readable `timestamp`
// claim is not cached (fail closed rather than guess a TTL). The file is re-read and merged: other
// processes share it.
func cachePut(key string, entry cachedSession) {
	if entry.ExpiresAt <= 0 {
		return
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	mem[key] = entry
	if !config.DiskCacheEnabled() {
		return
	}
	raw, err := shared.MarshalJSON(entry)
	if err != nil {
		slog.Warn("session cache: encode failed", "err", err)
		return
	}
	d := readDisk()
	d.Sessions[key] = raw
	writeDisk(d)
}

// dropSession forgets a token the BE rejected, in memory and on disk, unless it was already
// replaced.
func dropSession(key, token string) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if mem[key].Token == token {
		delete(mem, key)
	}
	if !config.DiskCacheEnabled() {
		return
	}
	d := readDisk()
	if entry, ok := d.entry(key); ok && entry.Token == token {
		delete(d.Sessions, key)
		writeDisk(d)
	}
}
