package server

import (
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// callError runs a tool expected to fail before touching any orchestrator and returns its error
// text.
func callError(t *testing.T, name string, args map[string]any) string {
	t.Helper()
	cs, _ := connect(t, newTestServer(t))
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || len(res.Content) != 1 {
		t.Fatalf("%s(%v): want one error block, got %+v", name, args, res)
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("%s: content = %T, want text", name, res.Content[0])
	}
	return text.Text
}

func TestFindOrderQueueItemsRefusesFolderWithoutOrchestrator(t *testing.T) {
	got := callError(t, "find_order_queue_items", m{"orderUid": "abcdefgh", "env": "prod", "folder": "Authorization"})
	if !strings.Contains(got, "pass `orchestrator` together with it") {
		t.Errorf("error = %s", got)
	}
}

func TestPullQueueItemRejectsAMalformedURLInTheHandler(t *testing.T) {
	got := callError(t, "pull_queue_item", m{"orchestrator": "uipath", "url": "not a url"})
	if !strings.Contains(got, "Invalid url") {
		t.Errorf("error = %s", got)
	}
}
