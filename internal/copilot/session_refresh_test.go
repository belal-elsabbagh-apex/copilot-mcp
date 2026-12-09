package copilot

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
)

const refreshPath = "/api/v1/physician/refresh"

// expiredToken is an access token past its expiry.
func expiredToken(clinic ...int) string {
	c := map[string]any{"id": 335, "timestamp": time.Now().Add(-time.Hour).UnixMilli()}
	if len(clinic) > 0 {
		c["activeClinicId"] = clinic[0]
	}
	return jwt(c)
}

// seedRenewable caches an entry whose access token is dead but whose refresh token is live and
// returns that refresh token.
func seedRenewable(env config.Env, be, email, scope string, clinic ...int) string {
	refresh := liveToken()
	var id *int64
	if len(clinic) > 0 {
		n := int64(clinic[0])
		id = &n
	}
	access := expiredToken(clinic...)
	cachePutEntry(SessionKey(env, be, email, scope), cachedSession{
		Scope:          scope,
		ActiveClinicID: id,
		Token:          access,
		Cookies:        map[string]string{"token": access, "refreshToken": refresh},
		ExpiresAt:      float64(time.Now().Add(-time.Hour).UnixMilli()),
	})
	return refresh
}

func refreshHandler(token, refreshToken string) func(http.ResponseWriter, string) {
	return func(w http.ResponseWriter, path string) {
		if path == refreshPath {
			fmt.Fprintf(w, `{"token":%q,"refreshToken":%q}`, token, refreshToken)
			return
		}
		defaultHandler(w, path)
	}
}

func TestExpiredAccessWithLiveRefreshTokenRefreshesInsteadOfLoggingIn(t *testing.T) {
	be := setup(t, nil)
	oldRefresh := seedRenewable(config.PreProd, be.URL, "ossm-preprod@example.com", "direct")
	newToken, newRefresh := liveToken(), liveToken()
	be.handler = refreshHandler(newToken, newRefresh)

	s := mustConnect(t, config.PreProd, "ossm")
	if !slices.Equal(be.paths(), []string{refreshPath}) || be.codes[0] != oldRefresh {
		t.Errorf("paths = %v, refreshcode matches old refresh token = %v; want one refresh carrying it", be.paths(), be.codes[0] == oldRefresh)
	}
	if s.Token != newToken {
		t.Error("session did not carry the refreshed access token")
	}
	got := readDisk().Sessions[SessionKey(config.PreProd, be.URL, "ossm-preprod@example.com", "direct")]
	if got.Token != newToken || got.Cookies["refreshToken"] != newRefresh || got.Cookies["token"] != newToken {
		t.Error("the refreshed pair was not written to the cache entry")
	}
	be.reset()
	mustConnect(t, config.PreProd, "ossm")
	if len(be.paths()) != 0 {
		t.Errorf("paths = %v, want the refreshed entry served from cache", be.paths())
	}
}

func TestRefreshableClinicEntryRefreshesWithoutSwitching(t *testing.T) {
	be := setup(t, nil)
	seedRenewable(config.Prod, be.URL, "support@example.com", "clinic:"+clinicUID, 25)
	be.handler = refreshHandler(liveToken(25), liveToken())
	s := mustConnect(t, config.Prod, "ossm")
	if !slices.Equal(be.paths(), []string{refreshPath}) || *s.ActiveClinicID != 25 {
		t.Errorf("paths = %v, want one refresh", be.paths())
	}
}

func TestDeadClinicEntryRefreshesTheSupportSessionThenSwitchesWithoutLogin(t *testing.T) {
	be := setup(t, nil)
	seedRenewable(config.Prod, be.URL, "support@example.com", "support")
	supportRefreshed := liveToken()
	be.handler = refreshHandler(supportRefreshed, liveToken())
	s := mustConnect(t, config.Prod, "ossm")
	if !slices.Equal(be.paths(), []string{refreshPath, switchPath}) || *s.ActiveClinicID != 25 {
		t.Errorf("paths = %v, want refresh support then switch-clinic, no login", be.paths())
	}
}

// withSupport replaces copilot.support.prod in the config the test BE reads.
func withSupport(t *testing.T, be *beServer, support map[string]any) {
	t.Helper()
	path := os.Getenv("COPILOT_MCP_CONFIG")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["copilot"]["support"] = map[string]any{"prod": support}
	if err := os.WriteFile(path, mustJSON(t, cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	config.ResetForTest()
}

func TestSSOOnlySupporterWithNothingRenewableGetsTheLoginCommand(t *testing.T) {
	be := setup(t, nil)
	withSupport(t, be, map[string]any{"be": be.URL, "email": "support@example.com"})
	_, err := Connect(t.Context(), config.Prod, "ossm")
	if err == nil || err.Error() != ssoLoginError(config.Prod).Error() {
		t.Fatalf("err = %v, want the SSO login instruction", err)
	}
	if len(be.paths()) != 0 {
		t.Errorf("paths = %v, want no BE call without a password or a refresh token", be.paths())
	}
	if _, err := ListClinics(t.Context(), config.Prod); err == nil || err.Error() != ssoLoginError(config.Prod).Error() {
		t.Errorf("ListClinics err = %v, want the SSO login instruction", err)
	}
}

func TestPasswordLoginAnsweringSSORequiredGetsTheLoginCommand(t *testing.T) {
	be := setup(t, nil)
	be.handler = func(w http.ResponseWriter, _ string) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"code":"SSO_REQUIRED"}`))
	}
	_, err := Connect(t.Context(), config.Prod, "ossm")
	if err == nil || err.Error() != ssoLoginError(config.Prod).Error() {
		t.Fatalf("err = %v, want the SSO login instruction", err)
	}
	if !slices.Equal(be.paths(), []string{loginPath}) {
		t.Errorf("paths = %v, want the one rejected login", be.paths())
	}
}

func TestARejectedRefreshFallsBackToPasswordLogin(t *testing.T) {
	be := setup(t, nil)
	seedRenewable(config.PreProd, be.URL, "ossm-preprod@example.com", "direct")
	be.handler = func(w http.ResponseWriter, path string) {
		if path == refreshPath {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		defaultHandler(w, path)
	}
	mustConnect(t, config.PreProd, "ossm")
	if !slices.Equal(be.paths(), []string{refreshPath, loginPath}) {
		t.Errorf("paths = %v, want refresh then login", be.paths())
	}
}
