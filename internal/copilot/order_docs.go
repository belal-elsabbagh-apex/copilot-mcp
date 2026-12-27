package copilot

// Surface an order's CDN documents (auth-screenshot PDF + medical-authorization summary PDF) as
// clickable links on get_order.
//
// The CDN (cdn.<env>.ehrcopilotbe.com) is CloudFront signed-cookie protected, so these URLs
// return 403 (MissingKey) to any plain request — they open only in a context that holds the signed
// cookies (the Copilot web app in the user's browser). We therefore NEVER fetch or
// existence-probe the CDN here; "exists" is decided from the BE's own signals: the order's
// hasAuthScreenshot flag, and the authoritative /medicalAuthorizations?orderUid= listing.

import (
	"context"
	"net/url"
	"regexp"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/shared"
)

// OrderDocument is one CDN document link. Kind is "authScreenshot" or "authSummary".
type OrderDocument struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

// CDNContext is the CDN origin + account slug documents live under.
type CDNContext struct{ Origin, Account string }

var cdnURLRe = regexp.MustCompile(`^(https?://[^/]+)/([^/]+)/`)

// CDNFromOrder parses origin + account from a CDN url the BE already stamped on the order
// (authScreenshotFileUrl is present even when the file is absent):
//
//	https://cdn.prod.ehrcopilotbe.com/ossm/orders/<uid>/screenshots/authScreen.pdf
//	-> {https://cdn.prod.ehrcopilotbe.com, ossm}
func CDNFromOrder(order BeOrder) *CDNContext {
	for _, key := range []string{"authScreenshotFileUrl", "authorizationResultURL"} {
		if m := cdnURLRe.FindStringSubmatch(order.Str(key)); m != nil {
			return &CDNContext{Origin: m[1], Account: m[2]}
		}
	}
	return nil
}

// cdnOrigin is the CloudFront origin documents live under in env; "" for an untagged client. It is
// keyed by env and not derived from the BE host: the private BE hosts share no name with the CDN.
func cdnOrigin(env config.Env) string {
	switch env {
	case config.Prod:
		return "https://cdn.prod.ehrcopilotbe.com"
	case config.PreProd:
		return "https://cdn.pre-prod.ehrcopilotbe.com"
	}
	return ""
}

// ResolveCDN resolves the CDN origin + account for an order. A url the BE stamped on the order wins
// (CDNFromOrder): it carries the account slug the BE really used. An order without one, such as a
// failed order, falls back to the env's CDN host + the account (the config profile), so its links
// still resolve. account may be "".
func ResolveCDN(order BeOrder, env config.Env, account string) *CDNContext {
	if cdn := CDNFromOrder(order); cdn != nil {
		return cdn
	}
	if origin := cdnOrigin(env); origin != "" && account != "" {
		return &CDNContext{Origin: origin, Account: account}
	}
	return nil
}

// firstString is the first non-empty string among order-entity keys.
func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, _ := m[k].(string); s != "" {
			return s
		}
	}
	return ""
}

// SummaryURLFor is the Summary.pdf url for one medical-authorization entity: prefer a direct url
// the BE may already provide, else construct {origin}/{account}/medicalAuthorizations/{uid}/
// summary.pdf from the entity's uid + the order's CDN context. "" if neither is resolvable (so
// the caller just omits it rather than emitting a broken link).
func SummaryURLFor(auth map[string]any, cdn *CDNContext) string {
	if direct := firstString(auth, "summaryUrl", "summaryFileUrl", "summaryPdfUrl", "resultUrl"); direct != "" {
		return direct
	}
	uid := firstString(auth, "uid", "medicalAuthorizationUid", "medicalAuthorizationsUid", "id")
	if cdn != nil && cdn.Origin != "" && cdn.Account != "" && uid != "" {
		return cdn.Origin + "/" + cdn.Account + "/medicalAuthorizations/" + uid + "/summary.pdf"
	}
	return ""
}

// OrderDocuments builds the list of CDN document links that actually exist for an order. Never
// fails (a failed medicalAuthorizations lookup just yields no summary link). account may be "".
func OrderDocuments(ctx context.Context, c Client, order BeOrder, orderUID, account string) []OrderDocument {
	docs := []OrderDocument{}
	cdn := ResolveCDN(order, c.Env(), account)

	// 1) auth-screenshot PDF — hasAuthScreenshot is the BE's existence signal. Prefer the url the
	//    BE stamped, else construct the deterministic CDN path so the link still resolves when the
	//    order carries no stamped url.
	if has, _ := order["hasAuthScreenshot"].(bool); has {
		shot := order.Str("authScreenshotFileUrl")
		if shot == "" && cdn != nil {
			shot = cdn.Origin + "/" + cdn.Account + "/orders/" + orderUID + "/screenshots/authScreen.pdf"
		}
		if shot != "" {
			docs = append(docs, OrderDocument{Kind: "authScreenshot", URL: shot})
		}
	}

	// 2) medical-authorization summary PDFs — the listing is the authoritative existence check
	//    (only real auths come back). A failed lookup falls through to the order-level fallback.
	if r, err := c.Req(ctx, "GET", "/api/v1/medicalAuthorizations?orderUid="+url.PathEscape(orderUID), ReqBody{}); err == nil {
		for _, a := range shared.EnvelopeRows(r.Data) {
			m, ok := a.(map[string]any)
			if !ok {
				continue
			}
			if u := SummaryURLFor(m, cdn); u != "" {
				docs = append(docs, OrderDocument{Kind: "authSummary", URL: u})
			}
		}
	}

	// 3) fallback: order-level result url, if the listing yielded nothing.
	hasSummary := false
	for _, d := range docs {
		hasSummary = hasSummary || d.Kind == "authSummary"
	}
	if u := order.Str("authorizationResultURL"); !hasSummary && u != "" {
		docs = append(docs, OrderDocument{Kind: "authSummary", URL: u})
	}
	return docs
}
