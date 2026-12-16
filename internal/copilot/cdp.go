package copilot

// A minimal Chrome DevTools Protocol client for the dedicated `copilot-mcp login` browser.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// devtoolsGet reads one JSON endpoint of a browser's remote-debugging HTTP server (base is
// http://127.0.0.1:<port>).
func devtoolsGet(ctx context.Context, base, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("devtools %s answered %d", path, res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

type cdpConn struct {
	ws   *websocket.Conn
	next int
}

func dialCDP(ctx context.Context, wsURL string) (*cdpConn, error) {
	ws, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		return nil, err
	}
	return &cdpConn{ws: ws}, nil
}

func (c *cdpConn) close() { _ = c.ws.CloseNow() }

// call sends one command and returns its result, skipping the events that interleave.
func (c *cdpConn) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.next++
	id := c.next
	if err := wsjson.Write(ctx, c.ws, map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	for {
		var msg struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := wsjson.Read(ctx, c.ws, &msg); err != nil {
			return nil, err
		}
		if msg.ID != id {
			continue
		}
		if msg.Error != nil {
			return nil, fmt.Errorf("cdp %s: %s", method, msg.Error.Message)
		}
		return msg.Result, nil
	}
}

func (c *cdpConn) browserSessionCookies(ctx context.Context, origin string) (ssoSession, error) {
	raw, err := c.call(ctx, "Network.getCookies", struct {
		URLs []string `json:"urls"`
	}{URLs: []string{origin + "/"}})
	if err != nil {
		return ssoSession{}, err
	}
	var res struct {
		Cookies []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"cookies"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return ssoSession{}, err
	}
	var session ssoSession
	for _, cookie := range res.Cookies {
		switch cookie.Name {
		case "token":
			session.Token = cookie.Value
		case "refreshToken":
			session.RefreshToken = cookie.Value
		}
	}
	return session, nil
}

// evalString evaluates a JS expression in the page and returns its string value ("" when the
// expression is null or not a string).
func (c *cdpConn) evalString(ctx context.Context, expr string) (string, error) {
	raw, err := c.call(ctx, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true})
	if err != nil {
		return "", err
	}
	var res struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", err
	}
	s, _ := res.Result.Value.(string)
	return s, nil
}
