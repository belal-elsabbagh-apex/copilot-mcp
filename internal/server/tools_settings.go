package server

import (
	"context"

	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/config"
	"github.com/belal-elsabbagh-apex/copilot-mcp/internal/copilot/settings"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func init() { addToolSet(registerSettingsTools) }

type diffSettingsArgs struct {
	Profile          string   `json:"profile" jsonschema:"Config profile"`
	Tags             []string `json:"tags,omitempty" jsonschema:"Section tags, e.g. ['orders']; omit for all"`
	Sections         []string `json:"sections,omitempty" jsonschema:"Exact section keys; omit for all"`
	EMR              string   `json:"emr,omitempty" jsonschema:"EMR type (e.g. 'NEXTGEN') to include emrDetailsSettings"`
	IncludeUnchanged bool     `json:"includeUnchanged,omitempty" jsonschema:"Also return identical sections"`
}

type listSettingSectionsArgs struct {
	Tag      string   `json:"tag,omitempty" jsonschema:"Only sections with this tag"`
	Sections []string `json:"sections,omitempty" jsonschema:"Only these section keys"`
	EMR      string   `json:"emr,omitempty" jsonschema:"EMR type to include the emr-details section for"`
}

type getSettingsArgs struct {
	Env        config.Env `json:"env" jsonschema:"Copilot env"`
	Profile    string     `json:"profile" jsonschema:"Config profile"`
	Tags       []string   `json:"tags,omitempty" jsonschema:"Section tags, e.g. ['orders']; omit for all"`
	Sections   []string   `json:"sections,omitempty" jsonschema:"Exact section keys; omit for all"`
	EMR        string     `json:"emr,omitempty" jsonschema:"EMR type (e.g. 'NEXTGEN') to include emrDetailsSettings"`
	Normalized bool       `json:"normalized,omitempty" jsonschema:"Strip UID/timestamp noise (default true); false keeps real UIDs, e.g. to copy one"`
}

type planSettingsSyncArgs struct {
	Profile       string   `json:"profile" jsonschema:"Config profile"`
	Tags          []string `json:"tags,omitempty" jsonschema:"Section tags, e.g. ['orders']"`
	Sections      []string `json:"sections,omitempty" jsonschema:"Exact section keys"`
	EMR           string   `json:"emr,omitempty" jsonschema:"EMR type to include emrDetailsSettings"`
	IncludeBodies bool     `json:"includeBodies,omitempty" jsonschema:"Include full request bodies (large; scope with sections first)"`
}

type applySettingsSyncArgs struct {
	Profile   string   `json:"profile" jsonschema:"Config profile"`
	Tags      []string `json:"tags,omitempty" jsonschema:"Same tags as the plan call"`
	Sections  []string `json:"sections,omitempty" jsonschema:"Same section keys as the plan call"`
	EMR       string   `json:"emr,omitempty" jsonschema:"EMR type to include emrDetailsSettings"`
	ActionIDs []string `json:"actionIds,omitempty" jsonschema:"plan_settings_sync action ids the user approved"`
	All       bool     `json:"all,omitempty" jsonschema:"Apply every planned action (instead of actionIds)"`
}

func diffSettings(ctx context.Context, req *mcp.CallToolRequest, in diffSettingsArgs) (any, error) {
	return settings.DiffSettings(ctx, settings.DiffSettingsOpts{
		Profile: in.Profile, Tags: in.Tags, Sections: in.Sections, EMR: in.EMR,
		IncludeUnchanged: in.IncludeUnchanged, OnProgress: stepProgress(ctx, req),
	})
}

func listSettingSections(_ context.Context, _ *mcp.CallToolRequest, in listSettingSectionsArgs) (any, error) {
	return settings.ListSettingSections(settings.ListSettingSectionsOpts{Tag: in.Tag, Sections: in.Sections, EMR: in.EMR})
}

func getSettings(ctx context.Context, req *mcp.CallToolRequest, in getSettingsArgs) (any, error) {
	return settings.GetSettings(ctx, settings.GetSettingsOpts{
		Env: in.Env, Profile: in.Profile, Tags: in.Tags, Sections: in.Sections, EMR: in.EMR,
		Normalized: in.Normalized, OnProgress: stepProgress(ctx, req),
	})
}

func planSettingsSync(ctx context.Context, req *mcp.CallToolRequest, in planSettingsSyncArgs) (any, error) {
	return settings.PlanSettingsSync(ctx, settings.PlanSettingsSyncOpts{
		Profile: in.Profile, Tags: in.Tags, Sections: in.Sections, EMR: in.EMR,
		IncludeBodies: in.IncludeBodies, OnProgress: stepProgress(ctx, req),
	})
}

func (s *Server) applySettingsSync(ctx context.Context, req *mcp.CallToolRequest, in applySettingsSyncArgs) (any, error) {
	return settings.ApplySettingsSync(ctx, settings.ApplySettingsSyncOpts{
		ApplyFilter: settings.ApplyFilter{ActionIDs: in.ActionIDs, All: in.All},
		Profile:     in.Profile, Tags: in.Tags, Sections: in.Sections, EMR: in.EMR,
		// Audit trail: surface every live write to the client log.
		OnWrite:    func(message string, data map[string]any) { s.mcpLog("warning", message, data) },
		OnProgress: stepProgress(ctx, req),
	})
}

func registerSettingsTools(s *Server) {
	addTool(s, &mcp.Tool{
		Name:  "diff_settings",
		Title: "Diff Copilot settings prod vs pre-prod",
		Description: "Diff an account's settings between prod and pre-prod. Env noise (UIDs, timestamps, dummy " +
			"emails, CDN hosts) is stripped and list items match by name, so only real drift shows. Scope " +
			"with tags and/or sections (AND; see list_setting_sections). One env: get_settings. To " +
			"reconcile: plan_settings_sync, then apply_settings_sync.",
		Annotations: readOnlyHints(true),
	}, diffSettings,
		MinLen("profile", 1),
		Default("includeUnchanged", false),
	)

	addTool(s, &mcp.Tool{
		Name:  "list_setting_sections",
		Title: "List settings sections",
		Description: "List the sections the settings tools scope to: key, label, tags, kind, derived (crawled " +
			"from order types, heavier) and, for lists, the matchKey. Pass keys as `sections` for scoping " +
			"finer than `tags`. Static catalog, no network.",
		Annotations: readOnlyHints(false), // pure catalog read — no external service
	}, listSettingSections)

	addTool(s, &mcp.Tool{
		Name:  "get_settings",
		Title: "Get one env's Copilot settings",
		Description: "One env's settings per section, normalized like diff_settings by default (list " +
			"sections add a row count). Scope with tags and/or sections (AND; see list_setting_sections); " +
			"crawled sections (specialties, referred-*, orders) are heavier.",
		Annotations: readOnlyHints(true),
	}, getSettings,
		Enum("env", config.Envs...),
		MinLen("profile", 1),
		Default("normalized", true),
	)

	addTool(s, &mcp.Tool{
		Name:  "plan_settings_sync",
		Title: "Plan an additive prod -> pre-prod settings sync",
		Description: "Plan, without writing, the additive actions that copy prod-only settings into " +
			"pre-prod, for apply_settings_sync. Domains: specialties (create specialties; merge " +
			"facilities/providers into existing ones) and orders (create under matching order types). " +
			"References are remapped prod -> pre by name; unmatched ones are dropped with a warning. Each " +
			"action has a stable id. Sections with no verified write endpoint are listed in skippedSections. " +
			"Also reports, never fixes, payer-link drift on facilities/providers present in both envs " +
			"(payerLinkFindings, matched by payer name).",
		Annotations: readOnlyHints(true), // planning only — apply_settings_sync executes
	}, planSettingsSync,
		MinLen("profile", 1),
		Default("includeBodies", false),
	)

	addTool(s, &mcp.Tool{
		Name:  "apply_settings_sync",
		Title: "Apply planned settings sync to pre-prod",
		Description: "Run planned additive prod -> pre-prod settings actions; never overwrites or deletes. It " +
			"takes no request bodies: it re-plans server-side (pass the plan's tags/sections) and runs only " +
			"the selection, either actionIds reviewed with the user or all=true (exactly one). Ids gone stale " +
			"since planning return in unmatchedIds. Every write is logged to the client.",
		// writes to pre-prod, but ADDITIVE ONLY (never overwrites/deletes) and idempotent: re-applying
		// once names match is a no-op (nothing left to plan).
		Annotations: writeHints(false, true),
	}, s.applySettingsSync,
		MinLen("profile", 1),
		OnProp("actionIds", func(sc *jsonschema.Schema) { sc.Items.MinLength = new(1) }),
	)
}
