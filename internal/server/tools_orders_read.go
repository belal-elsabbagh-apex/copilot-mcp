package server

import (
	"context"
	"net/url"
	"sync"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/copilot"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/shared"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func init() { addToolSet(registerOrderReadTools) }

// ---- get_order -------------------------------------------------------------

type getOrderArgs struct {
	OrderUID string     `json:"orderUid" jsonschema:"Order UID"`
	Env      config.Env `json:"env" jsonschema:"Copilot env"`
	Profile  string     `json:"profile" jsonschema:"Config profile"`
}

type getOrderResult struct {
	OrderUID string     `json:"orderUid"`
	Env      config.Env `json:"env"`
	copilot.OrderVerify
	Documents []copilot.OrderDocument `json:"documents,omitempty"`
}

// prefetchedClient serves one GET from a request already in flight (so get_order's
// medicalAuthorizations listing overlaps the order fetch) and passes everything else through.
type prefetchedClient struct {
	copilot.Client
	path string
	done chan struct{}
	resp copilot.Response
	err  error
}

func (c *prefetchedClient) Req(ctx context.Context, method, path string, body copilot.ReqBody) (copilot.Response, error) {
	if method != "GET" || path != c.path {
		return c.Client.Req(ctx, method, path, body)
	}
	select {
	case <-c.done:
		return c.resp, c.err
	case <-ctx.Done():
		return copilot.Response{}, ctx.Err()
	}
}

func getOrder(ctx context.Context, _ *mcp.CallToolRequest, in getOrderArgs) (any, error) {
	sess, err := copilot.Connect(ctx, in.Env, in.Profile)
	if err != nil {
		return nil, err
	}
	// The medicalAuthorizations listing only needs the uid, so it runs while the order is fetched;
	// OrderDocuments then reads the listing from the prefetch instead of re-requesting it.
	pre := &prefetchedClient{
		Client: sess.Client, done: make(chan struct{}),
		path: "/api/v1/medicalAuthorizations?orderUid=" + url.PathEscape(in.OrderUID),
	}
	fetchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	wg.Go(func() {
		defer close(pre.done)
		pre.resp, pre.err = sess.Client.Req(fetchCtx, "GET", pre.path, copilot.ReqBody{})
	})
	order, err := copilot.FetchOrder(ctx, pre, in.OrderUID)
	if err != nil {
		cancel()
		wg.Wait()
		return nil, err
	}
	docs := copilot.OrderDocuments(ctx, pre, order, in.OrderUID, in.Profile)
	return getOrderResult{OrderUID: in.OrderUID, Env: in.Env, OrderVerify: copilot.NormalizeOrder(order), Documents: docs}, nil
}

// ---- get_order_audit -------------------------------------------------------

type getOrderAuditArgs struct {
	OrderUID string     `json:"orderUid" jsonschema:"Order UID"`
	Env      config.Env `json:"env" jsonschema:"Copilot env"`
	Profile  string     `json:"profile" jsonschema:"Config profile"`
	Limit    int        `json:"limit,omitempty" jsonschema:"Entries per page (BE default 20)"`
	Order    string     `json:"order,omitempty" jsonschema:"asc = oldest first; desc = newest first (BE default)"`
	Cursor   string     `json:"cursor,omitempty" jsonschema:"nextCursor from the previous page"`
}

type getOrderAuditResult struct {
	Env config.Env `json:"env"`
	copilot.AuditPage
}

func getOrderAudit(ctx context.Context, _ *mcp.CallToolRequest, in getOrderAuditArgs) (any, error) {
	sess, err := copilot.Connect(ctx, in.Env, in.Profile)
	if err != nil {
		return nil, err
	}
	page, err := copilot.OrderAudit(ctx, sess.Client, in.OrderUID, copilot.AuditQuery{Limit: in.Limit, Order: in.Order, Cursor: in.Cursor})
	if err != nil {
		return nil, err
	}
	return getOrderAuditResult{Env: in.Env, AuditPage: page}, nil
}

// ---- search_orders ---------------------------------------------------------

// orderFilterArgs is the filter-dimension half of the search_orders input (TS
// orderFilterDimensionsSchema).
type orderFilterArgs struct {
	Type                 string   `json:"type,omitempty" jsonschema:"Order category: 'Outbound Referral' (default), 'PCP Notes', …"`
	Locations            []string `json:"locations,omitempty" jsonschema:"Location names (union). 'N/A' = orders with no location, which match no other value"`
	Insurances           []string `json:"insurances,omitempty" jsonschema:"Insurance/payer names"`
	Specialities         []string `json:"specialities,omitempty" jsonschema:"Speciality names; each expands to its referred facilities (intersected with referredTo when both are given)"`
	ReferredTo           []string `json:"referredTo,omitempty" jsonschema:"Referred facility/provider UUIDs (passed through) or name substrings (union)"`
	Affiliate            []string `json:"affiliate,omitempty" jsonschema:"Affiliate UUIDs or name substrings; the BE unions this with referredTo"`
	OrderType            []string `json:"orderType,omitempty" jsonschema:"Order type names, e.g. 'Referral', 'Consult'"`
	Urgency              []string `json:"urgency,omitempty" jsonschema:"Urgency names: Routine, Urgent, Emergent"`
	Pending              []string `json:"pending,omitempty" jsonschema:"Pending folder section"`
	ReferredToSources    []string `json:"referredToSources,omitempty" jsonschema:"Service location"`
	AuthRequired         []string `json:"authRequired,omitempty" jsonschema:"Authorization Required"`
	AuthStatus           []string `json:"authStatus,omitempty" jsonschema:"Authorization Status"`
	UploadStatusAuth     []string `json:"uploadStatusAuth,omitempty" jsonschema:"Upload Auth Status"`
	UploadStatusFax      []string `json:"uploadStatusFax,omitempty" jsonschema:"Upload Fax Status"`
	HasAuthScreenshot    *bool    `json:"hasAuthScreenshot,omitempty" jsonschema:"true = Pending Final Approval, false = Pending Review & Submission"`
	SendFax              *bool    `json:"sendFax,omitempty" jsonschema:"Send Fax"`
	MissingNotes         *bool    `json:"missingNotes,omitempty" jsonschema:"Missing Provider Notes"`
	MRN                  string   `json:"mrn,omitempty" jsonschema:"Exact MRN"`
	Search               string   `json:"search,omitempty" jsonschema:"Case-insensitive patient-name substring (not MRN or uid)"`
	FromDate             string   `json:"fromDate,omitempty" jsonschema:"Creation date from, MM-DD-YYYY (ISO is rejected); each bound works alone"`
	ToDate               string   `json:"toDate,omitempty" jsonschema:"Creation date to, MM-DD-YYYY"`
	OrderDateFrom        string   `json:"orderDateFrom,omitempty" jsonschema:"Order date from, MM-DD-YYYY"`
	OrderDateTo          string   `json:"orderDateTo,omitempty" jsonschema:"Order date to, MM-DD-YYYY"`
	AppointmentDateFrom  string   `json:"appointmentDateFrom,omitempty" jsonschema:"Appointment date from, MM-DD-YYYY"`
	AppointmentDateTo    string   `json:"appointmentDateTo,omitempty" jsonschema:"Appointment date to, MM-DD-YYYY"`
	SubmissionDateFrom   string   `json:"submissionDateFrom,omitempty" jsonschema:"Submission date from, MM-DD-YYYY"`
	SubmissionDateTo     string   `json:"submissionDateTo,omitempty" jsonschema:"Submission date to, MM-DD-YYYY"`
	NotificationDateFrom string   `json:"notificationDateFrom,omitempty" jsonschema:"Notification date from, MM-DD-YYYY"`
	NotificationDateTo   string   `json:"notificationDateTo,omitempty" jsonschema:"Notification date to, MM-DD-YYYY"`
}

// dimensions maps the tool args onto the domain's filter input (sort is search-only).
func (a orderFilterArgs) dimensions(sort string) copilot.OrderFilterDimensions {
	return copilot.OrderFilterDimensions{
		Type: a.Type, Locations: a.Locations, Insurances: a.Insurances, Specialities: a.Specialities, ReferredTo: a.ReferredTo,
		Affiliate: a.Affiliate, Urgency: a.Urgency, Pending: a.Pending, ReferredToSources: a.ReferredToSources,
		OrderType: a.OrderType, AuthRequired: a.AuthRequired, AuthStatus: a.AuthStatus,
		UploadStatusAuth: a.UploadStatusAuth, UploadStatusFax: a.UploadStatusFax,
		HasAuthScreenshot: a.HasAuthScreenshot, SendFax: a.SendFax, MissingNotes: a.MissingNotes,
		MRN: a.MRN, Search: a.Search, FromDate: a.FromDate, ToDate: a.ToDate,
		OrderDateFrom: a.OrderDateFrom, OrderDateTo: a.OrderDateTo,
		AppointmentDateFrom: a.AppointmentDateFrom, AppointmentDateTo: a.AppointmentDateTo,
		SubmissionDateFrom: a.SubmissionDateFrom, SubmissionDateTo: a.SubmissionDateTo,
		NotificationDateFrom: a.NotificationDateFrom, NotificationDateTo: a.NotificationDateTo,
		Sort: sort,
	}
}

type searchOrdersArgs struct {
	Env        config.Env `json:"env" jsonschema:"Copilot env"`
	Profile    string     `json:"profile" jsonschema:"Config profile"`
	PageSize   *int       `json:"pageSize,omitempty" jsonschema:"Rows per page (default 100)"`
	PageNumber *int       `json:"pageNumber,omitempty" jsonschema:"1-based page (default 1)"`
	Sort       string     `json:"sort,omitempty" jsonschema:"e.g. 'creationDate:desc'"`
	CountsOnly bool       `json:"countsOnly,omitempty" jsonschema:"Return per-folder counts (For Review, PCP Notes, Processing, Archived, with sub-buckets) instead of rows; no paging or sort"`
	orderFilterArgs
}

// searchOrders returns one page of slim rows, or with countsOnly the BE's per-folder counts for
// the same filter (the former get_order_category_stats tool, folded in so the 31 filter
// properties are declared once).
func searchOrders(ctx context.Context, _ *mcp.CallToolRequest, in searchOrdersArgs) (any, error) {
	if !in.CountsOnly {
		return copilot.SearchOrders(ctx, copilot.SearchOrdersArgs{
			Env: in.Env, Profile: in.Profile, PageSize: in.PageSize, PageNumber: in.PageNumber,
			OrderFilterDimensions: in.dimensions(in.Sort),
		})
	}
	if in.PageSize != nil || in.PageNumber != nil || in.Sort != "" {
		return nil, shared.Expectedf("countsOnly takes no pageSize, pageNumber or sort")
	}
	return copilot.GetOrderCategoryStats(ctx, copilot.CategoryStatsArgs{
		Env: in.Env, Profile: in.Profile, OrderFilterDimensions: in.dimensions(""),
	})
}

// ---- get_order_filter_options ----------------------------------------------

type filterOptionsArgs struct {
	Env     config.Env `json:"env" jsonschema:"Copilot env"`
	Profile string     `json:"profile" jsonschema:"Config profile"`
}

func getOrderFilterOptions(ctx context.Context, _ *mcp.CallToolRequest, in filterOptionsArgs) (any, error) {
	return copilot.GetOrderFilterOptions(ctx, in.Env, in.Profile)
}

// filterPatches are the schema rules of the filter dimensions (TS orderFilterDimensionsSchema).
func filterPatches() []Patch {
	itemEnum := func(vals ...string) func(*jsonschema.Schema) {
		return func(s *jsonschema.Schema) { Enum("", vals...).apply(s) }
	}
	uploadStatus := []string{"not_started", "completed", "failed", "in_progress"}
	return []Patch{
		ItemsOf("authRequired", itemEnum("Yes", "No", "Skip")),
		ItemsOf("authStatus", itemEnum("denied", "approved", "expired", "cancelled", "closed", "denied by Service Provider", "pending")),
		ItemsOf("uploadStatusAuth", itemEnum(uploadStatus...)),
		ItemsOf("uploadStatusFax", itemEnum(uploadStatus...)),
		ItemsOf("pending", itemEnum("auth", "time")),
		ItemsOf("referredToSources", itemEnum("internal", "external")),
	}
}

func registerOrderReadTools(s *Server) {
	addTool(s, &mcp.Tool{
		Name:  "get_order",
		Title: "Get a Copilot order",
		Description: "One order's normalized detail: status, patient, insurance and member id, type, facility, " +
			"place of service, auth requirement, appointment, ICD/CPT codes, progress-note presence, and " +
			"`documents` (auth-screenshot and medical-authorization PDF links that open only in a signed-in " +
			"Copilot browser session).",
		Annotations: readOnlyHints(true),
	}, getOrder,
		MinLen("orderUid", 8),
		Enum("env", config.Envs...),
		MinLen("profile", 1),
	)

	addTool(s, &mcp.Tool{
		Name:  "get_order_audit",
		Title: "Get a Copilot order's audit trail",
		Description: "An order's audit trail: who did what and when, the only BE record of the actor behind an " +
			"edit or submit. Items carry timestamp, source, actionGroup/action, actor and details. Page by " +
			"passing nextCursor back as cursor until it is null. A bot's /selected-facility write shows as " +
			"source 'http' under the queue-item token's user; an in-network check shows as ORDER_SUBMITTED. " +
			"'Referral Form *' changes hold PHI: keep output local.",
		Annotations: readOnlyHints(true),
	}, getOrderAudit,
		MinLen("orderUid", 8),
		Enum("env", config.Envs...),
		MinLen("profile", 1),
		Range("limit", 1, 1000),
		Enum("order", "asc", "desc"),
	)

	addTool(s, &mcp.Tool{
		Name:  "search_orders",
		Title: "Search Copilot orders",
		Description: "Filter an account's orders by location, insurance, speciality, referred-to, affiliate, " +
			"type, urgency, auth/upload status, MRN, patient name or date ranges. Returns slim non-PHI rows " +
			"(a filter narrowed to one insurance or orderType is not echoed per row), or with countsOnly the " +
			"per-folder counts; get_order has one order's detail. Name filters resolve like the Copilot UI " +
			"against get_order_filter_options: a case-insensitive exact name wins, else the one name " +
			"containing the value; none or several is an error listing the candidates. `resolved` shows " +
			"what each value became.",
		Annotations: readOnlyHints(true),
	}, searchOrders, append([]Patch{
		Enum("env", config.Envs...),
		MinLen("profile", 1),
		Range("pageSize", 1, 100),
		Default("countsOnly", false),
		OnProp("pageNumber", func(s *jsonschema.Schema) { s.Minimum = new(1.0) }),
		OnProp("sort", func(s *jsonschema.Schema) {
			s.Pattern = "^(creationDate|orderDate|submissionDate|appointmentDate|notificationDate):(asc|desc)$"
		}),
	}, filterPatches()...)...)

	addTool(s, &mcp.Tool{
		Name:  "get_order_filter_options",
		Title: "List Copilot order filter values",
		Description: "The values search_orders filters resolve against: " +
			"locations ('N/A' = no location), insurances, orderTypes, urgencies, and the speciality -> " +
			"facility -> affiliate tree with uids.",
		Annotations: readOnlyHints(true),
	}, getOrderFilterOptions,
		Enum("env", config.Envs...),
		MinLen("profile", 1),
	)
}
