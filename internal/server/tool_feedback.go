package server

import (
	"context"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func init() { addToolSet(registerFeedbackTools) }

type buildMcpIssueArgs struct {
	Kind    IssueKind `json:"kind" jsonschema:"bug, or feedback (idea, improvement, comment)"`
	Title   string    `json:"title" jsonschema:"Short summary"`
	Details string    `json:"details" jsonschema:"What happened or what is wanted, expected vs actual, steps. No credentials or PHI."`
	Tool    string    `json:"tool,omitempty" jsonschema:"Related tool name"`
}

func registerFeedbackTools(s *Server) {
	addTool(s, &mcp.Tool{
		Name:        "build_mcp_issue",
		Title:       "Build a GitHub issue about this server",
		Annotations: readOnlyHints(false), // pure string building — touches no external service
		Description: "Compose a GitHub issue (bug or feedback, no failure needed) about this MCP server; " +
			"posts nothing. File it with the host's GitHub tools from title/body/labels, or give the user " +
			"`url` (a prefilled new-issue link). Targets feedback.repositoryUrl (default: the copilot-mcp " +
			"repo) and works without config.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in buildMcpIssueArgs) (any, error) {
		// No config loaded is fine — feedback must still work, against the default repo.
		var repositoryURL string
		if cfg, err := config.Feedback(); err == nil {
			repositoryURL = cfg.RepositoryURL
		}
		return formatMcpIssue(in.Kind, in.Title, in.Details, in.Tool, s.Version, repositoryURL), nil
	},
		Enum("kind", KindBug, KindFeedback),
		MinLen("title", 8),
		MinLen("details", 20),
	)
}
