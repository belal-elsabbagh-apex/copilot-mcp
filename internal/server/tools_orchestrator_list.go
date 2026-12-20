package server

import (
	"context"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/memo"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/orchestrator"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func init() { addToolSet(registerOrchestratorListTools) }

type listQueueItemsArgs struct {
	Env          config.Env                   `json:"env" jsonschema:"Env; selects the orchestrator folder"`
	Orchestrator orchestrator.Orchestrator    `json:"orchestrator" jsonschema:"Orchestrator"`
	Queue        string                       `json:"queue" jsonschema:"Portal key/alias (e.g. 'PMG') or queue id"`
	QueueKind    orchestrator.QueueKind       `json:"queueKind,omitempty" jsonschema:"Which of a portal's queues (default submit)"`
	Status       orchestrator.QueueItemStatus `json:"status,omitempty" jsonschema:"Status filter"`
	Top          int                          `json:"top,omitempty" jsonschema:"Max items"`
}

type listQueueItemsOut struct {
	head
	Count int `json:"count"`
	orchestrator.ListQueueItemsResult
}

type listQueuesArgs struct {
	Env          config.Env                `json:"env" jsonschema:"Env; selects the orchestrator folder"`
	Orchestrator orchestrator.Orchestrator `json:"orchestrator" jsonschema:"Orchestrator"`
	Folder       string                    `json:"folder,omitempty" jsonschema:"Folder name override (wins over env)"`
	NameContains string                    `json:"nameContains,omitempty" jsonschema:"Queue name substring"`
	Top          int                       `json:"top,omitempty" jsonschema:"Max queues"`
}

type listQueuesOut struct {
	head
	Count  int                      `json:"count"`
	Queues []orchestrator.QueueCore `json:"queues"`
}

type faultedJobIssueArgs struct {
	Env          config.Env                `json:"env" jsonschema:"Env; selects the orchestrator folder"`
	Orchestrator orchestrator.Orchestrator `json:"orchestrator" jsonschema:"Orchestrator"`
	JobID        string                    `json:"jobId" jsonschema:"Faulted job id (e.g. from find_order_queue_items)"`
	Folder       string                    `json:"folder,omitempty" jsonschema:"Folder name override (wins over env)"`
	Repo         string                    `json:"repo,omitempty" jsonschema:"owner/name (default Apex-Medical-AI-Inc/RPAPlaywright)"`
	Labels       []string                  `json:"labels,omitempty" jsonschema:"Issue labels (default '<orchestrator>-fault', 'bug')"`
	Refresh      bool                      `json:"refresh,omitempty" jsonschema:"Bypass cached results and re-fetch from upstream."`
}

type faultedJobIssueOut struct {
	head
	orchestrator.FaultedJobIssueResult
}

func registerOrchestratorListTools(s *Server) {
	addTool(s, &mcp.Tool{
		Name:        "list_queue_items",
		Title:       "Browse a queue",
		Annotations: readOnlyHints(true),
		Description: "List a queue's items, newest first, PHI-light (specificContent null). `queue` is a portal " +
			"key/alias, resolved to its submit or sync queue, or a queue id from list_queues (required for " +
			"pre_prod UiPath, whose ids differ from the portal registry).",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in listQueueItemsArgs) (any, error) {
		b, err := backendOf(in.Orchestrator)
		if err != nil {
			return nil, err
		}
		res, err := withHeartbeat(ctx, req, "Orchestrator", heartbeatEvery, func() (orchestrator.ListQueueItemsResult, error) {
			return b.ListQueueItems(ctx, orchestrator.ListQueueItemsArgs{
				Env: in.Env, Queue: in.Queue, QueueKind: in.QueueKind, Status: in.Status, Top: in.Top,
			})
		})
		if err != nil {
			return nil, err
		}
		return listQueueItemsOut{head{in.Orchestrator, in.Env}, len(res.Items), res}, nil
	},
		envEnum(), orchestratorEnum(), MinLen("queue", 1),
		Enum("queueKind", orchestrator.QueueSubmit, orchestrator.QueueSync), Default("queueKind", orchestrator.QueueSubmit),
		Enum("status", orchestrator.QueueItemStatuses...),
		Range("top", 1, 200), Default("top", 50),
	)

	addTool(s, &mcp.Tool{
		Name:        "build_faulted_job_issue",
		Title:       "Build a GitHub issue for a faulted job",
		Annotations: readOnlyHints(true),
		Description: "Build, not post, a GitHub issue payload from a faulted job and its logs. File it with " +
			"the host's GitHub tools: search with searchQuery, " +
			"add recurrenceComment to a matching open issue, else create from title/body/labels. " +
			"faultSignature is stable across reruns. A failed log fetch returns logsError and the issue " +
			"is still built.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in faultedJobIssueArgs) (any, error) {
		ctx = memo.RefreshIf(ctx, in.Refresh)
		b, err := backendOf(in.Orchestrator)
		if err != nil {
			return nil, err
		}
		res, err := b.BuildFaultedJobIssue(ctx, orchestrator.FaultIssueArgs{
			Env: in.Env, JobID: in.JobID, Folder: in.Folder, Repo: in.Repo, Labels: in.Labels,
		})
		if err != nil {
			return nil, err
		}
		return faultedJobIssueOut{head{in.Orchestrator, in.Env}, res}, nil
	},
		envEnum(), orchestratorEnum(), MinLen("jobId", 1), Default("refresh", false),
	)

	addTool(s, &mcp.Tool{
		Name:        "list_queues",
		Title:       "List queues in a folder",
		Annotations: readOnlyHints(true),
		Description: "List the folder's queues by name: ids for list_queue_items / pull_queue_item and exact " +
			"names for add_queue_item (pre_prod ids differ from the portal registry). Creating queues is " +
			"not a tool.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listQueuesArgs) (any, error) {
		b, err := backendOf(in.Orchestrator)
		if err != nil {
			return nil, err
		}
		queues, err := b.ListQueues(ctx, orchestrator.ListQueuesArgs{
			Env: in.Env, Folder: in.Folder, NameContains: in.NameContains, Top: in.Top,
		})
		if err != nil {
			return nil, err
		}
		return listQueuesOut{head{in.Orchestrator, in.Env}, len(queues), queues}, nil
	},
		envEnum(), orchestratorEnum(), Range("top", 1, 200), Default("top", 100),
	)
}
