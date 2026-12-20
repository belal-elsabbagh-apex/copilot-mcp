package server

import (
	"context"
	"maps"
	"net/url"
	"slices"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/backends"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/orchestrator"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/queueitem"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/shared"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func init() { addToolSet(registerOrchestratorQueueTools) }

type buildQueueItemArgs struct {
	OrderUID     string                    `json:"orderUid" jsonschema:"Order UID (must exist in env)"`
	Env          config.Env                `json:"env" jsonschema:"Copilot env of the order; also sets the token and serverURL"`
	Profile      string                    `json:"profile" jsonschema:"Config profile"`
	Orchestrator orchestrator.Orchestrator `json:"orchestrator" jsonschema:"Orchestrator"`
	AutomationID string                    `json:"automationId,omitempty"`
}

type buildQueueItemOut struct {
	Payload any            `json:"payload"`
	Notes   []string       `json:"notes"`
	Meta    map[string]any `json:"meta"`
}

type findOrderArgs struct {
	OrderUID               string                    `json:"orderUid" jsonschema:"Copilot order UID"`
	Env                    config.Env                `json:"env" jsonschema:"Env; selects each orchestrator's folder"`
	Orchestrator           orchestrator.Orchestrator `json:"orchestrator,omitempty" jsonschema:"Search only this orchestrator; omit for all"`
	Folder                 string                    `json:"folder,omitempty"`
	Since                  string                    `json:"since,omitempty" jsonschema:"ISO floor on item creation: pass the order's creationDate (get_order); retried without it if nothing matches"`
	Top                    int                       `json:"top,omitempty" jsonschema:"Max items per orchestrator"`
	IncludeSpecificContent bool                      `json:"includeSpecificContent,omitempty"`
}

type findOrderOut struct {
	OrderUID string     `json:"orderUid"`
	Env      config.Env `json:"env"`
	backends.AcrossResult
}

type pullQueueItemArgs struct {
	Orchestrator orchestrator.Orchestrator `json:"orchestrator" jsonschema:"Orchestrator"`
	Env          config.Env                `json:"env,omitempty" jsonschema:"Env; UiPath derives it from url when given"`
	URL          string                    `json:"url,omitempty" jsonschema:"UiPath queue-item URL copied from the UI"`
	QueueID      string                    `json:"queueId,omitempty" jsonschema:"Apex queue id (list_queues)"`
	ItemID       string                    `json:"itemId,omitempty" jsonschema:"Queue item id (UiPath numeric, Apex uuid)"`
	FolderID     string                    `json:"folderId,omitempty" jsonschema:"UiPath numeric folder id override (without url)"`
}

type pullQueueItemOut struct {
	Orchestrator orchestrator.Orchestrator `json:"orchestrator"`
	orchestrator.PullQueueItemResult
}

// validateURL is zod's .url() (which the SDK's JSON-schema `format` does not enforce): a
// parseable absolute URL.
func validateURL(raw string) error {
	if u, err := url.Parse(raw); err != nil || u.Scheme == "" {
		return shared.Expectedf("Invalid arguments for tool pull_queue_item: url: Invalid url")
	}
	return nil
}

func registerOrchestratorQueueTools(s *Server) {
	addTool(s, &mcp.Tool{
		Name:        "build_queue_item",
		Title:       "Build a queue item from an order",
		Annotations: readOnlyHints(true), // BUILD ONLY — fetches an order, never POSTs
		Description: "Build, never post, the chosen orchestrator's queue-item request for an order, in that " +
			"orchestrator's wire format, with IsApproved false. Post it with add_queue_item (its " +
			"description maps the fields) or, for UiPath, yourself to meta.postUrl (see notes).",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in buildQueueItemArgs) (any, error) {
		built, err := withHeartbeat(ctx, req, "building queue item", heartbeatEvery, func() (queueitem.BuiltQueueItem, error) {
			return queueitem.Build(ctx, in.OrderUID, queueitem.Opts{Profile: in.Profile, Env: in.Env, AutomationID: in.AutomationID})
		})
		if err != nil {
			return nil, err
		}
		b, err := backendOf(in.Orchestrator)
		if err != nil {
			return nil, err
		}
		p, err := b.BuildQueueItemPayload(ctx, orchestrator.QueueItemPayloadArgs{
			Env: in.Env, QueueName: built.QueueName, OrderUID: in.OrderUID, Content: built.Content, BeBase: built.BeBase,
		})
		if err != nil {
			return nil, err
		}
		meta := maps.Clone(built.Meta)
		if meta == nil {
			meta = map[string]any{}
		}
		maps.Copy(meta, p.Meta)
		return buildQueueItemOut{p.Payload, slices.Concat(built.Notes, p.Notes), meta}, nil
	},
		MinLen("orderUid", 8), envEnum(), MinLen("profile", 1), orchestratorEnum(), MinLen("automationId", 1),
		// The description quotes `profile` in backticks, which a struct tag cannot hold.
		describe("automationId", "Automation id override; by default resolved from `profile`. An unknown "+
			"account gets a placeholder UUID and a warning note."),
	)

	addTool(s, &mcp.Tool{
		Name:        "find_order_queue_items",
		Title:       "Find an order's queue items and jobs",
		Annotations: readOnlyHints(true),
		Description: "Find the queue items a Copilot order flowed through and the jobs that ran them, on one " +
			"orchestrator or, with `orchestrator` omitted, all of them in parallel; a failing orchestrator " +
			"lands in searchErrors without hiding the others. Returns full specificContent (PHI; only the " +
			"token is redacted) to compare what Copilot sent with get_order. jobIds[<orchestrator>] lists " +
			"every run and retry of the items. count 0 without searchErrors: the order never reached an " +
			"orchestrator. Items with empty jobIds: queued, not picked up yet.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in findOrderArgs) (any, error) {
		bs, err := backends.SelectBackends(in.Orchestrator, in.Folder)
		if err != nil {
			return nil, err
		}
		found, err := withHeartbeat(ctx, req, "Orchestrator", heartbeatEvery, func() (backends.AcrossResult, error) {
			return backends.FindOrderAcross(ctx, orchestrator.FindOrderArgs{
				Env: in.Env, OrderUID: in.OrderUID, Folder: in.Folder, Since: in.Since, Top: in.Top,
				IncludeSpecificContent: in.IncludeSpecificContent,
			}, bs), nil
		})
		if err != nil {
			return nil, err
		}
		return findOrderOut{in.OrderUID, in.Env, found}, nil
	},
		MinLen("orderUid", 8), envEnum(), orchestratorEnum(), Range("top", 1, 500), Default("top", 50),
		Default("includeSpecificContent", true),
		describe("folder", "Folder override for the one `orchestrator` named (wins over env); refused without it"),
	)

	addTool(s, &mcp.Tool{
		Name:        "pull_queue_item",
		Title:       "Pull a queue item as a test payload",
		Annotations: readOnlyHints(true),
		Description: "Fetch one queue item as a ready-to-run test payload mapped to its portal, with " +
			"IsApproved forced false. UiPath: `url`, or itemId + env (+ folderId). Apex: env + queueId + itemId.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in pullQueueItemArgs) (any, error) {
		if in.URL != "" {
			if err := validateURL(in.URL); err != nil {
				return nil, err
			}
		}
		b, err := backendOf(in.Orchestrator)
		if err != nil {
			return nil, err
		}
		res, err := withHeartbeat(ctx, req, "Orchestrator", heartbeatEvery, func() (orchestrator.PullQueueItemResult, error) {
			return b.PullQueueItem(ctx, orchestrator.PullQueueItemArgs{
				Env: in.Env, URL: in.URL, QueueID: in.QueueID, ItemID: in.ItemID, FolderID: in.FolderID,
			})
		})
		if err != nil {
			return nil, err
		}
		return pullQueueItemOut{in.Orchestrator, res}, nil
	},
		orchestratorEnum(), envEnum(), MinLen("queueId", 1), MinLen("itemId", 1),
		// The SDK does not enforce `format`; the handler validates the URL (validateURL).
		OnProp("url", func(p *jsonschema.Schema) { p.Format = "uri" }),
	)
}
