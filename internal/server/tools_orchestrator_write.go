package server

import (
	"context"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/orchestrator"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func init() { addToolSet(registerOrchestratorWriteTools) }

// Every write is pre_prod-only: the schema refuses prod (preProdOnly), the backend asserts it
// again, and each write is logged to the client as an audit trail.

type addQueueItemArgs struct {
	Env             config.Env                     `json:"env" jsonschema:"pre_prod only"`
	Orchestrator    orchestrator.Orchestrator      `json:"orchestrator" jsonschema:"Orchestrator"`
	Queue           string                         `json:"queue" jsonschema:"UiPath: exact queue name. Apex: queue name (case-insensitive) or uuid (list_queues)"`
	Reference       string                         `json:"reference" jsonschema:"Item reference, e.g. '<PORTAL>-DEVTEST-<n>-<orderUid8>'"`
	SpecificContent map[string]any                 `json:"specificContent" jsonschema:"The item's SpecificContent (fixture or build_queue_item output)"`
	Priority        orchestrator.QueueItemPriority `json:"priority,omitempty"`
}

type addQueueItemOut struct {
	Orchestrator orchestrator.Orchestrator `json:"orchestrator"`
	orchestrator.AddQueueItemResult
}

type deleteQueueItemArgs struct {
	Env          config.Env                `json:"env" jsonschema:"pre_prod only"`
	Orchestrator orchestrator.Orchestrator `json:"orchestrator" jsonschema:"Orchestrator"`
	ItemID       string                    `json:"itemId" jsonschema:"Queue item id (list_queue_items; a positive integer on UiPath)"`
	QueueID      string                    `json:"queueId,omitempty" jsonschema:"Queue uuid: required for Apex, ignored by UiPath"`
}

type deleteQueueItemOut struct {
	Orchestrator orchestrator.Orchestrator `json:"orchestrator"`
	orchestrator.DeleteQueueItemResult
}

func registerOrchestratorWriteTools(s *Server) {
	addTool(s, &mcp.Tool{
		Name:  "add_queue_item",
		Title: "Post a queue item to a pre-prod queue",
		// additive — creates an item, never overwrites; each call mints a new item
		Annotations: writeHints(false, false),
		Description: "Post one item to a pre-prod queue. The safety guard forces IsApproved false, requires " +
			"a non-empty serverURL/queueUrl to match the configured pre-prod values, and rejects <TO-FILL> " +
			"placeholders. Apex takes match_value from specificContent.automationId (required) and ignores " +
			"priority. From build_queue_item, queue/reference/specificContent are, on UiPath, " +
			"payload.itemData.Name/.Reference/.SpecificContent; on Apex, meta.queueName, " +
			"payload.body.reference, payload.body.specific_content. Pace bulk posts about 1/s.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in addQueueItemArgs) (any, error) {
		b, err := backendOf(in.Orchestrator)
		if err != nil {
			return nil, err
		}
		res, err := b.AddQueueItem(ctx, orchestrator.AddQueueItemArgs{
			Env: in.Env, Queue: in.Queue, Reference: in.Reference, SpecificContent: in.SpecificContent, Priority: in.Priority,
		})
		if err != nil {
			return nil, err
		}
		// Audit trail: surface every orchestrator write to the client log.
		s.mcpLog("warning", "posted queue item to pre-prod queue '"+in.Queue+"'", map[string]any{
			"orchestrator": in.Orchestrator, "reference": in.Reference, "itemId": res.ItemID, "forced": res.Forced,
		})
		return addQueueItemOut{in.Orchestrator, res}, nil
	},
		preProdOnly(), orchestratorEnum(), MinLen("queue", 1), MinLen("reference", 1),
		Enum("priority", orchestrator.PriorityLow, orchestrator.PriorityNormal, orchestrator.PriorityHigh),
		Default("priority", orchestrator.PriorityNormal),
	)

	addTool(s, &mcp.Tool{
		Name:  "delete_queue_item",
		Title: "Delete a New pre-prod queue item",
		// deletes an item; idempotent because re-deleting fails safe (status is no longer New)
		Annotations: writeHints(true, true),
		Description: "Delete one pre-prod queue item, only while its status is New, e.g. stale test items " +
			"before re-enqueueing.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deleteQueueItemArgs) (any, error) {
		b, err := backendOf(in.Orchestrator)
		if err != nil {
			return nil, err
		}
		res, err := b.DeleteQueueItem(ctx, orchestrator.DeleteQueueItemArgs{Env: in.Env, ItemID: in.ItemID, QueueID: in.QueueID})
		if err != nil {
			return nil, err
		}
		s.mcpLog("warning", "deleted pre-prod queue item "+in.ItemID, map[string]any{
			"orchestrator": in.Orchestrator, "reference": res.Reference,
		})
		return deleteQueueItemOut{in.Orchestrator, res}, nil
	},
		preProdOnly(), orchestratorEnum(), MinLen("itemId", 1), MinLen("queueId", 1),
	)
}
