package copilot

// `copilot-mcp login` signs in through Chrome because the BE's SAML redirect URIs are fixed.
// The helper reads the session on the configured web origin and seeds the normal session cache.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/shared"
)

const (
	ssoTimeout   = 5 * time.Minute
	ssoPollEvery = time.Second
	// ssoIatSlack tolerates clock skew between the BE and this machine when telling a session
	// minted by this login from one left in the profile's localStorage by an earlier login.
	ssoIatSlack = time.Minute
)

// ssoDefaults are the web app URL and SAML slug per env (from the live FE bundles); pre_prod has no
// default FE, so it must come from copilot.support.pre_prod.fe.
var ssoDefaults = map[config.Env]struct{ fe, slug string }{
	config.Prod:    {"https://copilot.apexmedical.ai", "apex-staff"},
	config.PreProd: {"", "jefferson"},
}

// ssoTarget builds the authorize URL and the web app origin the session lands on.
func ssoTarget(env config.Env, s config.EnvCreds) (authorizeURL, feOrigin string, err error) {
	d := ssoDefaults[env]
	fe := cmp.Or(s.FE, d.fe)
	if fe == "" {
		return "", "", fmt.Errorf("copilot.support.%s.fe (the web app URL) is required for SSO login", env)
	}
	u, err := url.Parse(fe)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", "", fmt.Errorf("copilot.support.%s.fe %q is not an absolute URL", env, fe)
	}
	authorizeURL = fmt.Sprintf("%s/api/v1/sso/authorize/%s?login_hint=%s", strings.TrimRight(s.BE, "/"), url.PathEscape(cmp.Or(s.SSOSlug, d.slug)), url.QueryEscape(s.Email))
	return authorizeURL, u.Scheme + "://" + u.Host, nil
}

// ssoSession is the pair issued by the web sign-in.
type ssoSession struct {
	Token        string `json:"token"`
	RefreshToken string `json:"refreshToken"`
}

// parseSSOUser handles web builds that keep both tokens in localStorage.user.
func parseSSOUser(raw string, notBefore time.Time) (ssoSession, bool) {
	var s ssoSession
	if json.Unmarshal([]byte(raw), &s) != nil {
		return ssoSession{}, false
	}
	return s, s.mintedSince(notBefore)
}

func (s ssoSession) mintedSince(notBefore time.Time) bool {
	if s.Token == "" || s.RefreshToken == "" {
		return false
	}
	if shared.JWTClaim(s.Token, "id") == nil {
		return false
	}
	if _, ok := TokenExpiry(s.Token); !ok {
		return false
	}
	iat, _ := shared.JWTClaim(s.Token, "iat").(float64)
	return !time.Unix(int64(iat), 0).Before(notBefore)
}

// readSession looks for a finished sign-in in any page of the web app's origin.
func readSession(ctx context.Context, base, feOrigin string, notBefore time.Time) (ssoSession, bool) {
	var targets []struct {
		Type string `json:"type"`
		URL  string `json:"url"`
		WS   string `json:"webSocketDebuggerUrl"`
	}
	if devtoolsGet(ctx, base, "/json/list", &targets) != nil {
		return ssoSession{}, false
	}
	for _, t := range targets {
		if t.Type != "page" || t.WS == "" || (t.URL != feOrigin && !strings.HasPrefix(t.URL, feOrigin+"/")) {
			continue
		}
		conn, err := dialCDP(ctx, t.WS)
		if err != nil {
			continue
		}
		s, ok := readBrowserSession(ctx, conn, feOrigin, notBefore)
		conn.close()
		if ok {
			return s, true
		}
	}
	return ssoSession{}, false
}

func readBrowserSession(ctx context.Context, conn *cdpConn, feOrigin string, notBefore time.Time) (ssoSession, bool) {
	raw, err := conn.evalString(ctx, `localStorage.getItem("user")`)
	if err == nil {
		if s, ok := parseSSOUser(raw, notBefore); ok {
			return s, true
		}
	}
	// The web app can keep refreshToken in an HttpOnly cookie, not in localStorage.
	s, err := conn.browserSessionCookies(ctx, feOrigin)
	if err != nil || !sameClinicID(TokenClinicID(s.Token), TokenClinicID(s.RefreshToken)) {
		return ssoSession{}, false
	}
	return s, s.mintedSince(notBefore)
}

// pollSession waits for the sign-in to finish, until ctx ends.
func pollSession(ctx context.Context, base, feOrigin string, notBefore time.Time) (ssoSession, error) {
	tick := time.NewTicker(ssoPollEvery)
	defer tick.Stop()
	for {
		if s, ok := readSession(ctx, base, feOrigin, notBefore); ok {
			return s, nil
		}
		select {
		case <-ctx.Done():
			return ssoSession{}, ctx.Err()
		case <-tick.C:
		}
	}
}

// closeBrowser asks the browser to quit; best effort (it drops the connection as it exits).
func closeBrowser(base string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var v struct {
		WS string `json:"webSocketDebuggerUrl"`
	}
	if devtoolsGet(ctx, base, "/json/version", &v) != nil || v.WS == "" {
		return
	}
	conn, err := dialCDP(ctx, v.WS)
	if err != nil {
		return
	}
	defer conn.close()
	_, _ = conn.call(ctx, "Browser.close", map[string]any{})
}

// SSOLoginInfo is what a login reports: claims and times only, never token values.
type SSOLoginInfo struct {
	UserID           int64
	MFASource        string
	AccessExpiresAt  time.Time
	SessionStartedAt time.Time // zero when the token carries no sessionStartedAt
}

// SSOLogin caches a supporter session or switches it into the requested profile's clinic.
func SSOLogin(ctx context.Context, env config.Env, profile string, progress io.Writer) (SSOLoginInfo, error) {
	enabled, err := config.SessionCacheEnabled()
	if err != nil {
		return SSOLoginInfo{}, err
	}
	if !enabled {
		return SSOLoginInfo{}, fmt.Errorf("copilot.sessionCache is false: a login would be lost on exit — enable it first")
	}
	support, err := config.ResolveSupport(env)
	if err != nil {
		return SSOLoginInfo{}, err
	}
	clinicUID, err := ssoProfileClinic(env, profile, support.BE)
	if err != nil {
		return SSOLoginInfo{}, err
	}
	authorizeURL, feOrigin, err := ssoTarget(env, support)
	if err != nil {
		return SSOLoginInfo{}, err
	}

	notBefore := time.Now().Add(-ssoIatSlack)
	_, _ = fmt.Fprintf(progress, "opening %s\n", authorizeURL) // progress is best effort
	base, err := launchChrome(ctx, authorizeURL)
	if err != nil {
		return SSOLoginInfo{}, err
	}
	defer closeBrowser(base)

	_, _ = fmt.Fprintln(progress, "waiting for sign-in...")
	ctx, cancel := context.WithTimeout(ctx, ssoTimeout)
	defer cancel()
	s, err := pollSession(ctx, base, feOrigin, notBefore)
	if err != nil {
		return SSOLoginInfo{}, fmt.Errorf("no completed sign-in within %s (%w)", ssoTimeout, err)
	}

	entry, err := cacheSSOSession(ctx, env, support, clinicUID, s)
	if err != nil {
		return SSOLoginInfo{}, err
	}
	id, _ := shared.JWTClaim(entry.Token, "id").(float64)
	info := SSOLoginInfo{UserID: int64(id), AccessExpiresAt: time.UnixMilli(int64(entry.ExpiresAt))}
	info.MFASource, _ = shared.JWTClaim(entry.Token, "supportMfaSource").(string)
	if started, ok := shared.JWTClaim(entry.Token, "sessionStartedAt").(float64); ok {
		if started < 1e12 { // seconds rather than milliseconds
			started *= 1000
		}
		info.SessionStartedAt = time.UnixMilli(int64(started))
	}
	return info, nil
}

func ssoProfileClinic(env config.Env, profile, supportBE string) (string, error) {
	if profile == "" {
		return "", nil
	}
	auth, err := config.ResolveAuth(profile, env)
	if err != nil {
		return "", err
	}
	if auth.Mode != config.ModeSupport || strings.TrimRight(auth.BE, "/") != strings.TrimRight(supportBE, "/") {
		return "", fmt.Errorf("profile %q must use the %s SSO support backend", profile, env)
	}
	return auth.ClinicUID, nil
}

func cacheSSOSession(ctx context.Context, env config.Env, support config.EnvCreds, clinicUID string, s ssoSession) (cachedSession, error) {
	cookies := map[string]string{"token": s.Token, "refreshToken": s.RefreshToken}
	scope, token := "support", s.Token
	if clinicUID != "" {
		switched, err := doSwitchClinic(ctx, support.BE, env, cookies, clinicUID)
		if err != nil {
			return cachedSession{}, err
		}
		scope, token, cookies = "clinic:"+clinicUID, switched.token, switched.client.cookies()
	}
	clinicID := TokenClinicID(token)
	if clinicUID != "" && clinicID == nil {
		return cachedSession{}, fmt.Errorf("switch-clinic returned a clinic-less session")
	}
	if clinicUID != "" && (cookies["token"] != token || !sameClinicID(TokenClinicID(cookies["refreshToken"]), clinicID)) {
		return cachedSession{}, fmt.Errorf("switch-clinic did not return a matching clinic cookie pair")
	}
	if clinicUID == "" && clinicID != nil {
		return cachedSession{}, fmt.Errorf("browser signed in to a clinic; rerun login with --profile to choose the clinic to cache")
	}
	expiresAt, ok := TokenExpiry(token)
	if !ok || expiresAt <= float64(time.Now().UnixMilli()) {
		return cachedSession{}, fmt.Errorf("sign-in returned no usable session expiry")
	}
	key := SessionKey(env, support.BE, support.Email, scope)
	entry := cachedSession{Scope: scope, ActiveClinicID: clinicID, Token: token, Cookies: cookies, ExpiresAt: expiresAt}
	cachePutEntry(key, entry)
	if saved, ok := readDisk().Sessions[key]; !ok || saved.Token != token {
		return cachedSession{}, fmt.Errorf("signed in, but the session could not be written to %s", cachePath())
	}
	return entry, nil
}
