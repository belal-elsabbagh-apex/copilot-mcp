package copilot

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/chrome"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/memo"
)

const (
	clinicUID  = "b58a95cf-e53d-4eae-bf86-9a57ad624022"
	clinicUID2 = "c741d791-3e3b-4102-b95c-f94549949c9a"
	day        = 24 * time.Hour
	signIn     = 1_770_000_000
)

func jwt(claims map[string]any) string {
	b, _ := json.Marshal(claims)
	return "h." + base64.StdEncoding.EncodeToString(b) + ".s"
}

// sessionToken is a token of the sign-in authAt with life left; clinic adds activeClinicId.
func sessionToken(authAt int, life time.Duration, clinic ...int) string {
	c := map[string]any{"id": 335, "timestamp": time.Now().Add(life).UnixMilli(), "sessionAuthAt": authAt}
	if len(clinic) > 0 {
		c["activeClinicId"] = clinic[0]
	}
	return jwt(c)
}

func liveToken(clinic ...int) string { return sessionToken(signIn, day, clinic...) }

// fakeChrome stands in for the Chrome reader.
type fakeChrome struct {
	mu    sync.Mutex
	token string
	err   error
	reads int
	hosts []string
}

func (f *fakeChrome) read(_ context.Context, hosts []string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	f.hosts = hosts
	return f.token, f.err
}

func (f *fakeChrome) set(token string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.token, f.err = token, err
}

func (f *fakeChrome) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads
}

// beServer is a scripted BE recording every request path, body and Cookie header.
type beServer struct {
	*httptest.Server
	chrome  *fakeChrome
	mu      sync.Mutex
	reqs    []string
	bodies  []map[string]any
	cookies []string
	handler func(w http.ResponseWriter, path string)
}

func defaultHandler(w http.ResponseWriter, path string) {
	if strings.Contains(path, "support/switch-clinic") {
		fmt.Fprintf(w, `{"token":%q}`, liveToken(25))
		return
	}
	w.Write([]byte("{}"))
}

func (b *beServer) paths() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.reqs)
}

func (b *beServer) reset() {
	b.mu.Lock()
	b.reqs, b.bodies, b.cookies = nil, nil, nil
	b.mu.Unlock()
}

func (b *beServer) handle(h func(w http.ResponseWriter, path string)) {
	b.mu.Lock()
	b.handler = h
	b.mu.Unlock()
}

// setup writes the config + cache fixture, fakes Chrome and starts a scripted BE every URL points at.
func setup(t *testing.T, extraCopilot map[string]any) *beServer {
	t.Helper()
	b := &beServer{handler: defaultHandler, chrome: &fakeChrome{token: liveToken()}}
	b.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		b.mu.Lock()
		b.reqs = append(b.reqs, r.URL.Path)
		b.bodies = append(b.bodies, body)
		b.cookies = append(b.cookies, r.Header.Get("Cookie"))
		h := b.handler
		b.mu.Unlock()
		h(w, r.URL.Path)
	}))
	t.Cleanup(b.Close)
	account := map[string]any{"be": b.URL, "email": "support@example.com"}
	cp := map[string]any{
		"support": map[string]any{
			"prod":     account,
			"pre_prod": map[string]any{"be": b.URL, "email": "support@example.com", "fe": "https://pre-prod-web.example.com"},
		},
		"profiles": map[string]any{
			"ossm":  map[string]any{"prod": map[string]any{"clinicUid": clinicUID}, "pre_prod": map[string]any{"clinicUid": clinicUID}},
			"kafri": map[string]any{"prod": map[string]any{"clinicUid": clinicUID2}},
		},
	}
	for k, v := range extraCopilot {
		cp[k] = v
	}
	cfg, _ := json.Marshal(map[string]any{"copilot": cp, "uipath": map[string]any{"orchestratorUrl": "https://cloud.uipath.com/o/t/orchestrator_", "bearer": "x"}})
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COPILOT_MCP_CONFIG", cfgPath)
	t.Setenv("COPILOT_MCP_CACHE", filepath.Join(dir, "cache", "sessions.json"))
	config.ResetForTest()
	ResetSessionCacheForTest()
	restore := SetTokenSourceForTest(b.chrome.read)
	t.Cleanup(func() { restore(); config.ResetForTest(); ResetSessionCacheForTest() })
	return b
}

const switchPath = "/api/v1/support/switch-clinic"

func mustConnect(t *testing.T, env config.Env, profile string) Session {
	t.Helper()
	s, err := Connect(t.Context(), env, profile)
	if err != nil {
		t.Fatalf("Connect(%s, %s): %v", env, profile, err)
	}
	return s
}

// switchTo makes every switch-clinic answer with token.
func switchTo(token string) func(http.ResponseWriter, string) {
	return func(w http.ResponseWriter, p string) {
		if p == switchPath {
			fmt.Fprintf(w, `{"token":%q}`, token)
			return
		}
		w.Write([]byte("{}"))
	}
}

func statusFor(status int) func(http.ResponseWriter, string) {
	return func(w http.ResponseWriter, _ string) { w.WriteHeader(status) }
}

func TestTokenClaimsReadWellFormedTokens(t *testing.T) {
	tok := jwt(map[string]any{"id": 335, "timestamp": 1_770_000_000_000, "activeClinicId": 25})
	if ms, ok := TokenExpiry(tok); !ok || ms != 1_770_000_000_000 {
		t.Errorf("TokenExpiry = %v, %v", ms, ok)
	}
	if id := TokenClinicID(tok); id == nil || *id != 25 {
		t.Errorf("TokenClinicID = %v", id)
	}
}

func TestTokenClaimsAreAbsentForGarbageAndNonNumbers(t *testing.T) {
	for _, tok := range []string{"not-a-jwt", jwt(map[string]any{"id": 335}), jwt(map[string]any{"timestamp": "soon", "activeClinicId": "25"})} {
		if _, ok := TokenExpiry(tok); ok {
			t.Errorf("TokenExpiry(%q) ok, want absent", tok)
		}
		if TokenClinicID(tok) != nil {
			t.Errorf("TokenClinicID(%q) set, want nil", tok)
		}
	}
}

func TestTokenClaimsDecodeUnpaddedURLSafeSegments(t *testing.T) {
	seg := base64.RawURLEncoding.EncodeToString([]byte(`{"timestamp":5,"activeClinicId":7}`))
	if ms, ok := TokenExpiry("h." + seg + ".s"); !ok || ms != 5 {
		t.Errorf("TokenExpiry = %v, %v (Node's base64 decoding accepts url-safe, unpadded)", ms, ok)
	}
}

// Other tools compute this hash to read ~/.cache/copilot-mcp/sessions.json.
func TestSessionKeyIsStable(t *testing.T) {
	if got := SessionKey(config.Prod, "https://be.example.com", "s@example.com", "clinic:"+clinicUID); got != "0d7cece4f2444e15" {
		t.Errorf("SessionKey = %s", got)
	}
}

func TestConnectSwitchesTheChromeSessionIntoTheClinic(t *testing.T) {
	be := setup(t, nil)
	s := mustConnect(t, config.Prod, "ossm")
	if !slices.Equal(be.paths(), []string{switchPath}) || be.bodies[0]["clinicUid"] != clinicUID {
		t.Errorf("paths = %v, bodies = %v", be.paths(), be.bodies)
	}
	if be.cookies[0] != "token="+be.chrome.token {
		t.Error("switch-clinic must be authenticated by the Chrome access token alone")
	}
	if want := []string{"copilot.apexmedical.ai", "127.0.0.1"}; !slices.Equal(be.chrome.hosts, want) {
		t.Errorf("hosts = %v, want the env's web app and BE hosts %v", be.chrome.hosts, want)
	}
	if s.ClinicUID != clinicUID || s.ActiveClinicID != 25 || s.Client.Env() != config.Prod || s.Profile != "ossm" || s.Token == be.chrome.token {
		t.Errorf("session = %+v", s)
	}
}

func TestPreProdReadsItsOwnWebAppHost(t *testing.T) {
	be := setup(t, nil)
	mustConnect(t, config.PreProd, "ossm")
	if want := []string{"pre-prod-web.example.com", "127.0.0.1"}; !slices.Equal(be.chrome.hosts, want) {
		t.Errorf("hosts = %v, want %v", be.chrome.hosts, want)
	}
}

func TestNoChromeSessionSaysToSignInNamingTheEnvAndWebApp(t *testing.T) {
	be := setup(t, nil)
	be.chrome.set("", chrome.ErrNoSession)
	_, err := Connect(t.Context(), config.Prod, "ossm")
	want := "Copilot prod session missing or expired. Sign in to Copilot in Chrome, then try again (https://copilot.apexmedical.ai)"
	if err == nil || err.Error() != want || len(be.paths()) != 0 {
		t.Errorf("err = %v, paths = %v", err, be.paths())
	}
}

func TestARejectedSwitchSaysToSignInWithoutRetrying(t *testing.T) {
	be := setup(t, nil)
	be.handle(statusFor(http.StatusUnauthorized))
	_, err := Connect(t.Context(), config.Prod, "ossm")
	if err == nil || !strings.Contains(err.Error(), "Sign in to Copilot in Chrome") || len(be.paths()) != 1 {
		t.Errorf("err = %v, paths = %v", err, be.paths())
	}
}

func TestConnectRefusesAClinicLessSwitchToken(t *testing.T) {
	be := setup(t, nil)
	be.handle(switchTo(liveToken()))
	if _, err := Connect(t.Context(), config.Prod, "ossm"); err == nil || !strings.Contains(err.Error(), "clinic-less") {
		t.Fatalf("err = %v, want clinic-less refusal", err)
	}
	if len(readDisk().Sessions) != 0 {
		t.Error("a refused token was cached")
	}
}

func TestAHeldSessionIsServedWithoutReadingChromeAgain(t *testing.T) {
	be := setup(t, nil)
	mustConnect(t, config.Prod, "ossm")
	be.reset()
	mustConnect(t, config.Prod, "ossm")
	if len(be.paths()) != 0 || be.chrome.count() != 1 {
		t.Errorf("paths = %v, chrome reads = %d", be.paths(), be.chrome.count())
	}
}

func TestADiskEntryIsReusedOnlyForTheSameChromeSignIn(t *testing.T) {
	noClaim := jwt(map[string]any{"timestamp": time.Now().Add(day).UnixMilli(), "activeClinicId": 25})
	noClaimChrome := jwt(map[string]any{"timestamp": time.Now().Add(day).UnixMilli()})
	for name, c := range map[string]struct {
		cached, current string
		switches        int
	}{
		"same sign-in":            {liveToken(25), liveToken(), 0},
		"newer sign-in":           {liveToken(25), sessionToken(signIn+60, day), 1},
		"entry without the claim": {noClaim, liveToken(), 1},
		"neither has the claim":   {noClaim, noClaimChrome, 1},
	} {
		t.Run(name, func(t *testing.T) {
			be := setup(t, nil)
			be.handle(switchTo(c.cached))
			mustConnect(t, config.Prod, "ossm")
			ResetSessionCacheForTest() // a restart: memory gone, file kept
			be.reset()
			be.chrome.set(c.current, nil)
			be.handle(defaultHandler)
			mustConnect(t, config.Prod, "ossm")
			if len(be.paths()) != c.switches {
				t.Errorf("switches = %v, want %d", be.paths(), c.switches)
			}
		})
	}
}

func TestADiskEntryIsNotServedWhenChromeIsSignedOut(t *testing.T) {
	be := setup(t, nil)
	mustConnect(t, config.Prod, "ossm")
	ResetSessionCacheForTest()
	be.chrome.set("", chrome.ErrNoSession)
	if _, err := Connect(t.Context(), config.Prod, "ossm"); err == nil {
		t.Error("an unverifiable disk entry was served")
	}
}

func TestATokenInsideTheSkewIsReMinted(t *testing.T) {
	be := setup(t, nil)
	be.handle(switchTo(sessionToken(signIn, 5*time.Minute, 25)))
	mustConnect(t, config.Prod, "ossm")
	be.handle(defaultHandler)
	mustConnect(t, config.Prod, "ossm")
	if len(be.paths()) != 2 || be.chrome.count() != 2 {
		t.Errorf("paths = %v, chrome reads = %d; want a fresh read and switch", be.paths(), be.chrome.count())
	}
}

func TestAFailedReMintKeepsATokenThatStillWorks(t *testing.T) {
	be := setup(t, nil)
	held := sessionToken(signIn, 5*time.Minute, 25)
	be.handle(switchTo(held))
	mustConnect(t, config.Prod, "ossm")
	be.chrome.set("", chrome.ErrNoSession)
	if s := mustConnect(t, config.Prod, "ossm"); s.Token != held {
		t.Error("want the held token")
	}
}

func TestAFailedReMintDoesNotServeATokenAboutToExpire(t *testing.T) {
	be := setup(t, nil)
	be.handle(switchTo(sessionToken(signIn, 10*time.Second, 25)))
	mustConnect(t, config.Prod, "ossm")
	be.chrome.set("", chrome.ErrNoSession)
	if _, err := Connect(t.Context(), config.Prod, "ossm"); err == nil {
		t.Error("want the signed-out error")
	}
}

// rejectFirst answers 401 to every request carrying a token in rejected, switching to next.
func (b *beServer) rejectUntilSwitched(next string) {
	switched := false
	b.handle(func(w http.ResponseWriter, p string) {
		switch {
		case p == switchPath:
			switched = true
			fmt.Fprintf(w, `{"token":%q}`, next)
		case !switched:
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.Write([]byte("{}"))
		}
	})
}

func TestARejectedTokenIsReImportedOnceAndTheRequestRetriedOnce(t *testing.T) {
	be := setup(t, nil)
	s := mustConnect(t, config.PreProd, "ossm")
	be.reset()
	next := liveToken(26)
	be.rejectUntilSwitched(next)
	r, err := ReqWithReauth(t.Context(), s.Client, "PUT", "/api/v1/orders/u1", ReqBody{})
	if err != nil || r.Status != 200 {
		t.Fatalf("r = %+v, err = %v", r, err)
	}
	if want := []string{"/api/v1/orders/u1", switchPath, "/api/v1/orders/u1"}; !slices.Equal(be.paths(), want) || be.chrome.count() != 2 {
		t.Errorf("paths = %v, chrome reads = %d", be.paths(), be.chrome.count())
	}
	if be.cookies[2] != "token="+next {
		t.Error("the retry must carry the re-switched token")
	}
}

func TestAPersistentRejectionStopsAfterOneRetry(t *testing.T) {
	be := setup(t, nil)
	s := mustConnect(t, config.PreProd, "ossm")
	be.reset()
	be.handle(func(w http.ResponseWriter, p string) {
		if p != switchPath {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		defaultHandler(w, p)
	})
	r, err := ReqWithReauth(t.Context(), s.Client, "PUT", "/api/v1/orders/u1", ReqBody{})
	if err != nil || r.Status != 401 || len(be.paths()) != 3 {
		t.Errorf("r = %d, err = %v, paths = %v", r.Status, err, be.paths())
	}
}

// A call site that does not retry still forgets the token, so the next call mints a new one.
func TestA401DropsTheHeldTokenFromMemoryAndDisk(t *testing.T) {
	be := setup(t, nil)
	s := mustConnect(t, config.Prod, "ossm")
	be.handle(statusFor(http.StatusUnauthorized))
	if _, err := s.Client.Req(t.Context(), "GET", "/api/v1/orders/locations", ReqBody{}); err != nil {
		t.Fatal(err)
	}
	if len(readDisk().Sessions) != 0 {
		t.Error("the rejected token is still on disk")
	}
	be.reset()
	be.handle(defaultHandler)
	mustConnect(t, config.Prod, "ossm")
	if !slices.Equal(be.paths(), []string{switchPath}) {
		t.Errorf("paths = %v, want a fresh switch", be.paths())
	}
}

func TestConcurrentConnectsShareOneSwitch(t *testing.T) {
	be := setup(t, nil)
	be.handle(func(w http.ResponseWriter, p string) {
		time.Sleep(50 * time.Millisecond) // widen the race window
		defaultHandler(w, p)
	})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { mustConnect(t, config.Prod, "ossm") })
	}
	wg.Wait()
	if !slices.Equal(be.paths(), []string{switchPath}) {
		t.Errorf("paths = %v, want one switch", be.paths())
	}
}

func TestListClinicsUsesTheChromeTokenWithoutSwitching(t *testing.T) {
	be := setup(t, nil)
	be.handle(func(w http.ResponseWriter, _ string) {
		fmt.Fprintf(w, `{"clinics":[{"clinicUid":%q,"name":"OSSM Clinic","lastActiveAt":"2026-09-07T00:00:00Z","ownerEmail":"owner@ossm.example.com"},{"clinicUid":%q,"name":"Hassan Kafri","lastActiveAt":null}]}`, clinicUID, clinicUID2)
	})
	clinics, err := ListClinics(t.Context(), config.Prod)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(be.paths(), []string{"/api/v1/support/clinics"}) || be.cookies[0] != "token="+be.chrome.token {
		t.Errorf("paths = %v", be.paths())
	}
	b, _ := json.Marshal(clinics)
	want := fmt.Sprintf(`[{"clinicUid":%q,"name":"OSSM Clinic","lastActiveAt":"2026-09-07T00:00:00Z","ownerEmail":"owner@ossm.example.com"},{"clinicUid":%q,"name":"Hassan Kafri","lastActiveAt":null,"ownerEmail":""}]`, clinicUID, clinicUID2)
	if string(b) != want {
		t.Errorf("clinics = %s\nwant %s", b, want)
	}
}

// ---- disk cache ------------------------------------------------------------------

func TestDiskCacheHoldsOnlyTheSwitchedSession(t *testing.T) {
	be := setup(t, nil)
	refresh := jwt(map[string]any{"refresh": true})
	be.handle(func(w http.ResponseWriter, p string) {
		http.SetCookie(w, &http.Cookie{Name: "refreshToken", Value: refresh})
		defaultHandler(w, p)
	})
	s := mustConnect(t, config.Prod, "ossm")
	path := cachePath()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("cache file mode = %v, want 0600", fi.Mode().Perm())
	}
	if di, _ := os.Stat(filepath.Dir(path)); di.Mode().Perm() != 0o700 {
		t.Errorf("cache dir mode = %v, want 0700", di.Mode().Perm())
	}
	raw, _ := os.ReadFile(path)
	for what, secret := range map[string]string{"account email": "@example.com", "Chrome token": be.chrome.token, "refresh token": refresh} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("cache file holds the %s", what)
		}
	}
	entry, ok := readDisk().entry(SessionKey(config.Prod, be.URL, "support@example.com", "clinic:"+clinicUID))
	if !ok || entry.Token != s.Token || entry.Cookies["token"] != s.Token || entry.Scope != "clinic:"+clinicUID || *entry.ActiveClinicID != 25 {
		t.Errorf("entry = %+v, %v", entry, ok)
	}
}

func TestDiskWriteLeavesOtherEntriesAsTheyWere(t *testing.T) {
	setup(t, nil)
	foreign := `{"token":"t","expiresAt":1,"ownedBy":"another tool"}`
	if err := memo.WriteAtomic(filepath.Dir(cachePath()), filepath.Base(cachePath()), []byte(`{"version":1,"sessions":{"foreign":`+foreign+`}}`)); err != nil {
		t.Fatal(err)
	}
	mustConnect(t, config.Prod, "ossm")
	d := readDisk()
	if string(d.Sessions["foreign"]) != foreign || len(d.Sessions) != 2 {
		t.Errorf("sessions = %s", d.Sessions)
	}
}

func TestSessionCacheFalseNeverWritesTheFile(t *testing.T) {
	setup(t, map[string]any{"sessionCache": false})
	mustConnect(t, config.Prod, "ossm")
	if _, err := os.Stat(cachePath()); !os.IsNotExist(err) {
		t.Errorf("cache file exists (stat err %v), want none with sessionCache:false", err)
	}
}

func TestACorruptOrWrongVersionCacheFileReadsAsEmpty(t *testing.T) {
	setup(t, nil)
	for _, content := range []string{"{", `{"version":2,"sessions":{}}`, `{"version":1}`} {
		if err := memo.WriteAtomic(filepath.Dir(cachePath()), filepath.Base(cachePath()), []byte(content)); err != nil {
			t.Fatal(err)
		}
		if d := readDisk(); len(d.Sessions) != 0 {
			t.Errorf("readDisk(%q) = %+v, want empty", content, d)
		}
	}
}

func TestCachePathHonorsOverrideThenAbsoluteXDG(t *testing.T) {
	t.Setenv("COPILOT_MCP_CACHE", "")
	t.Setenv("XDG_CACHE_HOME", "relative/dir")
	home, _ := os.UserHomeDir()
	if got, want := cachePath(), filepath.Join(home, ".cache", "copilot-mcp", "sessions.json"); got != want {
		t.Errorf("relative XDG: %s, want %s (invalid XDG is treated as unset)", got, want)
	}
	t.Setenv("XDG_CACHE_HOME", "/xdg")
	if got := cachePath(); got != "/xdg/copilot-mcp/sessions.json" {
		t.Errorf("cachePath = %s", got)
	}
	t.Setenv("COPILOT_MCP_CACHE", "/x/y.json")
	if got := cachePath(); got != "/x/y.json" {
		t.Errorf("cachePath = %s", got)
	}
}
