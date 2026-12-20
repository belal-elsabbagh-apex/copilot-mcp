package server

import (
	"context"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/orchestrator"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/sweep"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func init() { addToolSet(registerSweepTools) }

type findStuckOrdersArgs struct {
	Env            config.Env                `json:"env" jsonschema:"Copilot env"`
	Profile        string                    `json:"profile" jsonschema:"Config profile"`
	ScanPages      int                       `json:"scanPages,omitempty" jsonschema:"Pages of 50 orders to scan"`
	Statuses       []string                  `json:"statuses,omitempty" jsonschema:"Override the stuck status set"`
	OlderThanHours float64                   `json:"olderThanHours,omitempty" jsonschema:"Minimum order age in hours (needs a parseable row date)"`
	CrossCheck     bool                      `json:"crossCheck,omitempty" jsonschema:"Correlate each order to its queue items and jobs for a verdict"`
	Orchestrator   orchestrator.Orchestrator `json:"orchestrator,omitempty" jsonschema:"With crossCheck: only this orchestrator; omit for all"`
	Since          string                    `json:"since,omitempty" jsonschema:"ISO floor for the queue-item search; each order's own creationDate already applies, so set it only to move the floor later"`
	Top            int                       `json:"top,omitempty" jsonschema:"Max queue items per order per orchestrator (crossCheck)"`
}

func findStuckOrders(ctx context.Context, req *mcp.CallToolRequest, in findStuckOrdersArgs) (any, error) {
	return sweep.FindStuckOrders(ctx, sweep.Args{
		Env: in.Env, Profile: in.Profile, ScanPages: in.ScanPages, Statuses: in.Statuses,
		OlderThanHours: in.OlderThanHours, CrossCheck: in.CrossCheck, Orchestrator: in.Orchestrator,
		Since: in.Since, Top: in.Top, OnProgress: stepProgress(ctx, req),
	})
}

func registerSweepTools(s *Server) {
	addTool(s, &mcp.Tool{
		Name:  "find_stuck_orders",
		Title: "Find stuck Copilot orders",
		Description: "Flag recent orders in a non-terminal status (default inProgress/incomplete/pending). " +
			"crossCheck=true adds a per-order verdict from the newest queue item and its latest job " +
			"attempt, on one orchestrator or all: no-job, job-never-started (reaped before any worker ran: " +
			"a credential/config fix, not order data), job-faulted, job-running, queued-not-picked-up, " +
			"job-successful-order-stuck, job-found, or 'error: …' (the lookup failed; not no-job). PHI-safe.",
		Annotations: readOnlyHints(true),
	}, findStuckOrders,
		Enum("env", config.Envs...),
		MinLen("profile", 1),
		Range("scanPages", 1, 20), Default("scanPages", 8),
		OnProp("olderThanHours", func(s *jsonschema.Schema) { s.Minimum = new(0.0) }),
		Default("crossCheck", false),
		Enum("orchestrator", orchestrator.Orchestrators...),
		Range("top", 1, 500), Default("top", 50),
	)
}
