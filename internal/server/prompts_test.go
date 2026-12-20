package server

import (
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRegistersExactlyTheWorkflowPrompts(t *testing.T) {
	cs, _ := connect(t, newTestServer(t))
	res, err := cs.ListPrompts(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range res.Prompts {
		got = append(got, p.Name)
	}
	slices.Sort(got)
	want := []string{"clone-and-verify-order", "inspect-settings", "reconcile-settings", "send-mcp-feedback"}
	if !slices.Equal(got, want) {
		t.Errorf("prompts = %v, want %v", got, want)
	}
}

func getPrompt(t *testing.T, cs *mcp.ClientSession, name string, args map[string]string) (string, error) {
	t.Helper()
	res, err := cs.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: name, Arguments: args})
	if err != nil {
		return "", err
	}
	if len(res.Messages) != 1 || res.Messages[0].Role != "user" {
		t.Fatalf("%s: messages = %+v, want one user message", name, res.Messages)
	}
	return res.Messages[0].Content.(*mcp.TextContent).Text, nil
}

func TestInspectSettingsAsksForAnEnvOnlyWhenNoneWasGiven(t *testing.T) {
	cs, _ := connect(t, newTestServer(t))
	without, err := getPrompt(t, cs, "inspect-settings", map[string]string{"profile": "ossm"})
	if err != nil {
		t.Fatal(err)
	}
	with, _ := getPrompt(t, cs, "inspect-settings", map[string]string{"profile": "ossm", "env": "prod"})
	if !strings.Contains(without, "confirm with the user which env") || strings.Contains(with, "confirm with the user which env") {
		t.Error("env reminder must appear exactly when env is omitted")
	}
	if !strings.Contains(with, `get_settings (profile="ossm", env="prod")`) {
		t.Errorf("prompt = %q, want the env threaded into the tool call", with)
	}
}

func TestSendFeedbackPromptTreatsAnythingButBugAsFeedback(t *testing.T) {
	cs, _ := connect(t, newTestServer(t))
	got, _ := getPrompt(t, cs, "send-mcp-feedback", map[string]string{"summary": "x", "kind": "idea"})
	if !strings.Contains(got, `kind="feedback"`) || !strings.HasPrefix(got, "File feedback about") {
		t.Errorf("prompt = %q, want feedback framing for an unknown kind", got)
	}
}

func TestPromptRejectsMissingAndTooShortArgumentsAsInvalidParams(t *testing.T) {
	cs, _ := connect(t, newTestServer(t))
	for name, args := range map[string]map[string]string{"short": {"profile": ""}, "missing": {}} {
		_, err := getPrompt(t, cs, "inspect-settings", args)
		if err == nil || !strings.Contains(err.Error(), "Invalid arguments for prompt inspect-settings") {
			t.Errorf("%s: err = %v, want an invalid-arguments error", name, err)
		}
	}
}

func complete(t *testing.T, cs *mcp.ClientSession, ref *mcp.CompleteReference, arg, value string) []string {
	t.Helper()
	res, err := cs.Complete(t.Context(), &mcp.CompleteParams{Ref: ref, Argument: mcp.CompleteParamsArgument{Name: arg, Value: value}})
	if err != nil {
		t.Fatal(err)
	}
	return res.Completion.Values
}

func TestCompletionSuggestsEnvsAndPortals(t *testing.T) {
	useConfig(t, validConfig(nil))
	cs, _ := connect(t, New("test"))
	prompt := func(name string) *mcp.CompleteReference {
		return &mcp.CompleteReference{Type: "ref/prompt", Name: name}
	}

	if got := complete(t, cs, prompt("inspect-settings"), "env", "p"); !slices.Equal(got, []string{"prod", "pre_prod"}) {
		t.Errorf("env completion = %v, want the full list (TS completable does not prefix-filter)", got)
	}
	if got := complete(t, cs, prompt("clone-and-verify-order"), "uid", ""); len(got) != 0 {
		t.Errorf("completion for an argument without suggestions = %v, want none", got)
	}
	portal := &mcp.CompleteReference{Type: "ref/resource", URI: portalTemplate}
	if got := complete(t, cs, portal, "name", "p"); !slices.Equal(got, []string{"PMG", "PCA"}) {
		t.Errorf("portal completion for %q = %v, want PMG, PCA", "p", got)
	}
}
