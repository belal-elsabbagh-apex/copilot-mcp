package copilot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
)

func TestSSOTargetBuildsTheAuthorizeURLFromDefaultsAndOverrides(t *testing.T) {
	creds := config.EnvCreds{BE: "https://be.example/", Email: "a+b@example.com"}
	got, origin, err := ssoTarget(config.Prod, creds)
	if err != nil || got != "https://be.example/api/v1/sso/authorize/apex-staff?login_hint=a%2Bb%40example.com" || origin != "https://copilot.apexmedical.ai" {
		t.Errorf("prod = %q, %q, %v", got, origin, err)
	}
	creds.FE, creds.SSOSlug = "https://fe.example:8443/app", "other"
	got, origin, err = ssoTarget(config.PreProd, creds)
	if err != nil || !strings.Contains(got, "/authorize/other?") || origin != "https://fe.example:8443" {
		t.Errorf("pre_prod override = %q, %q, %v", got, origin, err)
	}
	creds.FE, creds.SSOSlug = "", ""
	if got, _, err = ssoTarget(config.PreProd, creds); err == nil {
		t.Errorf("pre_prod without fe = %q, want an error", got)
	}
}

func TestParseDevToolsPortReadsTheFirstLine(t *testing.T) {
	if p, err := parseDevToolsPort("41234\n/devtools/browser/abc\n"); err != nil || p != 41234 {
		t.Errorf("port = %d, %v", p, err)
	}
	for _, bad := range []string{"", "\n/devtools/x", "0\n", "abc\n"} {
		if p, err := parseDevToolsPort(bad); err == nil {
			t.Errorf("parseDevToolsPort(%q) = %d, want an error", bad, p)
		}
	}
}

func ssoUserJSON(t *testing.T, claims map[string]any, refresh string) string {
	t.Helper()
	return string(mustJSON(t, map[string]string{"token": jwt(claims), "refreshToken": refresh}))
}

func TestParseSSOUserNeedsACompleteSessionMintedByThisLogin(t *testing.T) {
	notBefore := time.Now().Add(-time.Minute)
	good := map[string]any{"id": 335, "iat": time.Now().Unix(), "timestamp": time.Now().Add(time.Hour).UnixMilli()}
	if s, ok := parseSSOUser(ssoUserJSON(t, good, "r"), notBefore); !ok || s.RefreshToken != "r" {
		t.Errorf("complete session = %+v, %v", s, ok)
	}
	stale := map[string]any{"id": 335, "iat": time.Now().Add(-time.Hour).Unix(), "timestamp": time.Now().Add(time.Hour).UnixMilli()}
	noID := map[string]any{"iat": time.Now().Unix(), "timestamp": time.Now().Add(time.Hour).UnixMilli()}
	noExpiry := map[string]any{"id": 335, "iat": time.Now().Unix()}
	for name, raw := range map[string]string{
		"left over from an earlier login": ssoUserJSON(t, stale, "r"),
		"no id claim":                     ssoUserJSON(t, noID, "r"),
		"no timestamp claim":              ssoUserJSON(t, noExpiry, "r"),
		"no refresh token":                ssoUserJSON(t, good, ""),
		"not JSON":                        "null",
	} {
		if _, ok := parseSSOUser(raw, notBefore); ok {
			t.Errorf("%s: accepted, want not ready", name)
		}
	}
}

func fakeDevtools(t *testing.T, origin, user string, cookies map[string]string) string {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	cookieRows := make([]map[string]string, 0, len(cookies))
	for name, value := range cookies {
		cookieRows = append(cookieRows, map[string]string{"name": name, "value": value})
	}
	mux.HandleFunc("/json/list", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode([]map[string]string{
			{"type": "page", "url": "https://login.microsoftonline.com/x", "webSocketDebuggerUrl": "ws://" + srv.Listener.Addr().String() + "/never"},
			{"type": "page", "url": origin + "/#/sso/session", "webSocketDebuggerUrl": "ws://" + srv.Listener.Addr().String() + "/page"},
		})
	})
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		for {
			var req struct {
				ID     int    `json:"id"`
				Method string `json:"method"`
			}
			if wsjson.Read(r.Context(), ws, &req) != nil {
				return
			}
			// An event first: call() must skip it and still match its own id.
			wsjson.Write(r.Context(), ws, map[string]any{"method": "Runtime.executionContextCreated"})
			if req.Method == "Network.getCookies" {
				wsjson.Write(r.Context(), ws, map[string]any{"id": req.ID, "result": map[string]any{"cookies": cookieRows}})
				continue
			}
			wsjson.Write(r.Context(), ws, map[string]any{"id": req.ID, "result": map[string]any{"result": map[string]any{"type": "string", "value": user}}})
		}
	})
	return srv.URL
}

func TestPollSessionReadsLocalStorageFromThePageOnTheWebAppOrigin(t *testing.T) {
	const origin = "https://copilot.example"
	claims := map[string]any{"id": 335, "iat": time.Now().Unix(), "timestamp": time.Now().Add(time.Hour).UnixMilli()}
	base := fakeDevtools(t, origin, ssoUserJSON(t, claims, "refresh-1"), nil)
	s, err := pollSession(t.Context(), base, origin, time.Now().Add(-time.Minute))
	if err != nil || s.RefreshToken != "refresh-1" {
		t.Errorf("session = %+v, err = %v", s, err)
	}
}

func TestPollSessionUsesHttpOnlyCookiesWhenLocalStorageLacksRefreshToken(t *testing.T) {
	const origin = "https://copilot.example"
	now := time.Now()
	claims := map[string]any{"id": 335, "iat": now.Unix(), "timestamp": now.Add(time.Hour).UnixMilli(), "activeClinicId": 33}
	access := jwt(claims)
	refresh := jwt(map[string]any{"id": 335, "iat": now.Unix(), "timestamp": now.Add(time.Hour).UnixMilli(), "activeClinicId": 33, "kind": "refresh"})
	base := fakeDevtools(t, origin, ssoUserJSON(t, claims, ""), map[string]string{"token": access, "refreshToken": refresh})
	s, ok := readSession(t.Context(), base, origin, now.Add(-time.Minute))
	if !ok || s.Token != access || s.RefreshToken != refresh {
		t.Fatal("did not recover the clinic's session from its cookies")
	}
}

func TestPollSessionTimesOutWhileTheProfileOnlyHoldsAStaleSession(t *testing.T) {
	const origin = "https://copilot.example"
	stale := map[string]any{"id": 335, "iat": time.Now().Add(-time.Hour).Unix(), "timestamp": time.Now().Add(time.Hour).UnixMilli()}
	base := fakeDevtools(t, origin, ssoUserJSON(t, stale, "old"), nil)
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if s, err := pollSession(ctx, base, origin, time.Now().Add(-time.Minute)); err == nil {
		t.Errorf("session = %+v, want a timeout", s)
	}
}
