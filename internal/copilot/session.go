package copilot

// The single auth chokepoint for the Copilot BE: the Chrome session, switch-clinic and session
// caching. Nothing else in this codebase may POST to support/switch-clinic.
//
// This server never signs in and never renews a token: a new Copilot sign-in invalidates the
// previous one, so the only session is the one the user is signed in to in their own Google Chrome
// (internal/chrome). Its access token lists the support account's clinics and switches into a
// profile's clinic (switching works from a clinic-less or clinic-scoped token, signs nothing out
// and consumes no refresh token: backend decision APXSEC-108, R-7).
//
// Switched clinic sessions are cached by (env, be, email, `clinic:<uid>`) in memory and, by
// default, on disk (session_cache.go). The Chrome session itself is never written anywhere.

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/chrome"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/shared"
)

// Session is an authenticated BE connection, switched into the profile's clinic.
type Session struct {
	Client         Client // tagged with env
	Env            config.Env
	Profile        string
	ClinicUID      string
	ActiveClinicID int64
	Token          string
}

// Clinic is one entry of the support account's clinic listing.
type Clinic struct {
	ClinicUID    string  `json:"clinicUid"`
	Name         string  `json:"name"`
	LastActiveAt *string `json:"lastActiveAt"`
	OwnerEmail   string  `json:"ownerEmail"`
}

// ---- pure helpers -----------------------------------------------------------

// TokenExpiry is the JWT `timestamp` claim (already milliseconds), ok=false when absent/malformed.
func TokenExpiry(token string) (ms float64, ok bool) {
	v, ok := shared.JWTClaim(token, "timestamp").(float64)
	return v, ok && !math.IsInf(v, 0) && !math.IsNaN(v)
}

// TokenClinicID is the JWT `activeClinicId` claim, nil when absent/malformed (a clinic-less token).
func TokenClinicID(token string) *int64 {
	v, ok := shared.JWTClaim(token, "activeClinicId").(float64)
	if !ok {
		return nil
	}
	n := int64(v)
	return &n
}

// sessionAuthAt is the JWT claim naming the sign-in a token descends from; switch-clinic carries it
// over, so it tells whether a cached clinic token belongs to the current Chrome sign-in.
func sessionAuthAt(token string) (claim string, ok bool) {
	switch value := shared.JWTClaim(token, "sessionAuthAt").(type) {
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64), true
	case string:
		return value, value != ""
	default:
		return "", false
	}
}

func sameSignIn(cached, current string) bool {
	a, hasA := sessionAuthAt(cached)
	b, hasB := sessionAuthAt(current)
	return hasA && hasB && a == b
}

// SessionKey is the hashed cache key, so the on-disk cache carries no account email. Other tools
// compute the same hash to read the cache: sha256("env|be|email|scope") hex, first 16 chars.
func SessionKey(env config.Env, be, email, scope string) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%s|%s|%s", env, be, email, scope))
	return hex.EncodeToString(sum[:])[:16]
}

// ---- the Chrome session ------------------------------------------------------

// TokenSource returns the newest live Copilot access token signed in to Google Chrome for any of
// hosts (chrome.Reader.Token).
type TokenSource func(ctx context.Context, hosts []string) (string, error)

var chromeToken TokenSource = chrome.System().Token

// SetTokenSourceForTest replaces the Chrome reader. Tests only.
func SetTokenSourceForTest(source TokenSource) (restore func()) {
	previous := chromeToken
	chromeToken = source
	return func() { chromeToken = previous }
}

// defaultWebApps is the web app URL per env when copilot.support.<env>.fe is unset; pre_prod has
// none.
var defaultWebApps = map[config.Env]string{config.Prod: "https://copilot.apexmedical.ai", config.PreProd: ""}

// signedOut is the one actionable answer when Chrome holds no usable session.
func signedOut(env config.Env, webApp string) error {
	return shared.Expectedf("Copilot %s session missing or expired. Sign in to Copilot in Chrome, then try again (%s)", env, webApp)
}

// readChrome reads env's current Chrome access token, from the cookies of its web app or BE host.
func readChrome(ctx context.Context, env config.Env, fe, be string) (token, webApp string, err error) {
	webApp = cmp.Or(fe, defaultWebApps[env])
	if webApp == "" {
		return "", "", shared.Expectedf("copilot.support.%s.fe (the web app URL) is required: the session is read from that site's Chrome cookies", env)
	}
	var hosts []string
	for _, address := range []string{webApp, be} {
		parsed, err := url.Parse(address)
		if err != nil || parsed.Hostname() == "" {
			return "", "", shared.Expectedf("copilot %s: %q is not an absolute URL", env, address)
		}
		hosts = append(hosts, parsed.Hostname())
	}
	token, err = chromeToken(ctx, hosts)
	if errors.Is(err, chrome.ErrNoSession) {
		return "", "", signedOut(env, webApp)
	}
	return token, webApp, err
}

// ChromeSignIn reports when env's Chrome sign-in expires. It never exposes the token.
func ChromeSignIn(ctx context.Context, env config.Env) (expires time.Time, err error) {
	support, err := config.ResolveSupport(env)
	if err != nil {
		return time.Time{}, err
	}
	token, _, err := readChrome(ctx, env, support.FE, support.BE)
	if err != nil {
		return time.Time{}, err
	}
	ms, _ := TokenExpiry(token)
	return time.UnixMilli(int64(ms)), nil
}

// ---- clinic sessions ---------------------------------------------------------

var flights singleflight.Group

// skew is how long before expiry a clinic token is re-minted.
const skew = 10 * time.Minute

// ResetSessionCacheForTest clears the in-memory cache. Tests only — does not touch disk (tests
// point COPILOT_MCP_CACHE at a tmp file).
func ResetSessionCacheForTest() {
	cacheMu.Lock()
	clear(mem)
	cacheMu.Unlock()
}

// clinicRef names one clinic session: who it is for and where it is cached.
type clinicRef struct {
	env  config.Env
	auth config.EnvAuth
	key  string
}

func (c clinicRef) scope() string { return "clinic:" + c.auth.ClinicUID }

func remaining(entry cachedSession) time.Duration {
	return time.Until(time.UnixMilli(int64(entry.ExpiresAt)))
}

// switchClinic mints the clinic-scoped session from the Chrome access token.
func switchClinic(ctx context.Context, clinic clinicRef, access, webApp string) (cachedSession, error) {
	client := newHTTPClient(clinic.auth.BE, clinic.env, map[string]string{"token": access})
	r, err := client.Req(ctx, "POST", "/api/v1/support/switch-clinic", ReqBody{JSON: map[string]any{"clinicUid": clinic.auth.ClinicUID}})
	if err != nil {
		return cachedSession{}, err
	}
	if r.Status == http.StatusUnauthorized {
		return cachedSession{}, signedOut(clinic.env, webApp)
	}
	if r.Status >= 400 {
		return cachedSession{}, fmt.Errorf("switch-clinic failed %d for clinic %s: %s", r.Status, clinic.auth.ClinicUID, shared.SliceUTF16(r.Text, 300))
	}
	token, _ := shared.StringProp(r.Data, "token")
	if token == "" {
		return cachedSession{}, fmt.Errorf("switch-clinic succeeded but returned no token for clinic %s", clinic.auth.ClinicUID)
	}
	activeClinicID := TokenClinicID(token)
	if activeClinicID == nil {
		return cachedSession{}, fmt.Errorf("switch-clinic returned a clinic-less token for %s — refusing to use it", clinic.auth.ClinicUID)
	}
	// The jar must carry the switched token, never the Chrome one it was seeded with.
	cookies := client.cookies()
	cookies["token"] = token
	expiresAt, _ := TokenExpiry(token)
	return cachedSession{Scope: clinic.scope(), ActiveClinicID: activeClinicID, Token: token, Cookies: cookies, ExpiresAt: expiresAt}, nil
}

// mintClinic reads Chrome once and returns a clinic session for that sign-in. With fromDisk, a
// token another run switched from the same sign-in is reused.
func mintClinic(ctx context.Context, clinic clinicRef, fromDisk bool) (cachedSession, error) {
	access, webApp, err := readChrome(ctx, clinic.env, clinic.auth.FE, clinic.auth.BE)
	if err != nil {
		return cachedSession{}, err
	}
	var disk cachedSession
	usable := false
	if fromDisk {
		disk, usable = diskSession(clinic.key)
		usable = usable && disk.Scope == clinic.scope() && TokenClinicID(disk.Token) != nil && sameSignIn(disk.Token, access)
	}
	if usable && remaining(disk) > skew {
		remember(clinic.key, disk)
		return disk, nil
	}
	minted, err := switchClinic(ctx, clinic, access, webApp)
	if err != nil {
		if usable && remaining(disk) > chrome.MinLife {
			slog.Warn("session re-mint failed; keeping the cached token", "env", clinic.env, "err", err)
			remember(clinic.key, disk)
			return disk, nil
		}
		return cachedSession{}, err
	}
	cachePut(clinic.key, minted)
	return minted, nil
}

// clinicSession serves the held session until it is inside the skew, then re-mints; a failed
// re-mint keeps a token that still works.
func clinicSession(ctx context.Context, clinic clinicRef) (cachedSession, error) {
	held, ok := heldSession(clinic.key)
	if ok && remaining(held) > skew {
		return held, nil
	}
	minted, err := mintClinic(ctx, clinic, true)
	if err != nil && ok && remaining(held) > chrome.MinLife {
		slog.Warn("session re-mint failed; keeping the held token", "env", clinic.env, "err", err)
		return held, nil
	}
	return minted, err
}

// remintClinic replaces a token the BE rejected: drop it, read Chrome again, switch again.
// Concurrent rejections share one re-mint.
func remintClinic(ctx context.Context, clinic clinicRef, rejected string) (cachedSession, error) {
	return shared.SingleFlight(ctx, &flights, "remint:"+clinic.key, func(ctx context.Context) (cachedSession, error) {
		if held, ok := heldSession(clinic.key); ok && held.Token != rejected && remaining(held) > chrome.MinLife {
			return held, nil
		}
		dropSession(clinic.key, rejected)
		return mintClinic(ctx, clinic, false)
	})
}

// sessionClient is a clinic session's Client: a 401 forgets the token, Reauth replaces it.
type sessionClient struct {
	*httpClient
	clinic clinicRef
}

func (c *sessionClient) Req(ctx context.Context, method, path string, body ReqBody) (Response, error) {
	sent := c.token()
	r, err := c.httpClient.Req(ctx, method, path, body)
	if err == nil && r.Status == http.StatusUnauthorized {
		dropSession(c.clinic.key, sent)
	}
	return r, err
}

func (c *sessionClient) Reauth(ctx context.Context) error {
	entry, err := remintClinic(ctx, c.clinic, c.token())
	if err != nil {
		return err
	}
	c.setCookies(entry.Cookies)
	return nil
}

// Connect returns profile's clinic session in env, from cache while fresh. Concurrent calls for
// the same (env, be, email, clinic) share one switch.
func Connect(ctx context.Context, env config.Env, profile string) (Session, error) {
	auth, err := config.ResolveAuth(profile, env)
	if err != nil {
		return Session{}, err
	}
	clinic := clinicRef{env: env, auth: auth}
	clinic.key = SessionKey(env, auth.BE, auth.Email, clinic.scope())
	entry, err := shared.SingleFlight(ctx, &flights, clinic.key, func(ctx context.Context) (cachedSession, error) {
		return clinicSession(ctx, clinic)
	})
	if err != nil {
		return Session{}, err
	}
	// Non-nil: switchClinic and the disk read both require the claim.
	activeClinicID := *TokenClinicID(entry.Token)
	return Session{
		Client:         &sessionClient{httpClient: newHTTPClient(auth.BE, env, entry.Cookies), clinic: clinic},
		Env:            env,
		Profile:        profile,
		ClinicUID:      auth.ClinicUID,
		ActiveClinicID: activeClinicID,
		Token:          entry.Token,
	}, nil
}

// ListClinics lists the support account's clinics for env.
func ListClinics(ctx context.Context, env config.Env) ([]Clinic, error) {
	support, err := config.ResolveSupport(env)
	if err != nil {
		return nil, err
	}
	access, webApp, err := readChrome(ctx, env, support.FE, support.BE)
	if err != nil {
		return nil, err
	}
	r, err := newHTTPClient(support.BE, env, map[string]string{"token": access}).Req(ctx, "GET", "/api/v1/support/clinics", ReqBody{})
	if err != nil {
		return nil, err
	}
	if r.Status == http.StatusUnauthorized {
		return nil, signedOut(env, webApp)
	}
	if r.Status >= 400 {
		return nil, fmt.Errorf("list clinics failed %d: %s", r.Status, shared.SliceUTF16(r.Text, 300))
	}
	list, ok := shared.Prop(r.Data, "clinics").([]any)
	if !ok {
		return []Clinic{}, nil
	}
	out := make([]Clinic, len(list))
	for i, c := range list {
		out[i].ClinicUID, _ = shared.StringProp(c, "clinicUid")
		out[i].Name, _ = shared.StringProp(c, "name")
		if s, ok := shared.StringProp(c, "lastActiveAt"); ok {
			out[i].LastActiveAt = &s
		}
		out[i].OwnerEmail, _ = shared.StringProp(c, "ownerEmail")
	}
	return out, nil
}

// ClinicOwnerEmail is the owner email of one clinic, "" when the clinic isn't listed.
func ClinicOwnerEmail(ctx context.Context, env config.Env, clinicUID string) (string, error) {
	clinics, err := ListClinics(ctx, env)
	if err != nil {
		return "", err
	}
	for _, c := range clinics {
		if c.ClinicUID == clinicUID {
			return c.OwnerEmail, nil
		}
	}
	return "", nil
}
