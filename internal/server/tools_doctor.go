package server

import (
	"context"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/doctor"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func init() { addToolSet(registerDoctorTool) }

type doctorArgs struct {
	Profile string `json:"profile" jsonschema:"Config profile to check"`
}

func runDoctor(ctx context.Context, req *mcp.CallToolRequest, in doctorArgs) (any, error) {
	return doctor.Run(ctx, in.Profile, stepProgress(ctx, req))
}

func registerDoctorTool(s *Server) {
	addTool(s, &mcp.Tool{
		Name:  "doctor",
		Title: "Check the server's connections",
		Description: "Check connectivity for prod and pre-prod: Copilot login and clinic scope, one UiPath " +
			"call per folder, and, when configured, Apex login and folder resolution (an unconfigured Apex " +
			"is optional). Use to debug setup.",
		Annotations: readOnlyHints(true),
	}, runDoctor, MinLen("profile", 1))
}
