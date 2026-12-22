package config

import "github.com/belal-elsabbagh-apex/copilot-mcp/internal/shared"

// Config is the validated single-file shape: { copilot, uipath, apex?, feedback? }. Unknown
// keys (which the TS schemas passed through) are ignored. A *Config returned by Load is shared
// and immutable by convention: never mutate it.
type Config struct {
	Copilot  CopilotConfig `json:"copilot"`
	Uipath   UipathConfig  `json:"uipath"`
	Apex     *ApexFile     `json:"apex,omitempty"`
	Feedback *FeedbackFile `json:"feedback,omitempty"`
}

// SupportAccount is one env's support account: batch BE base URL, account email (part of the
// session cache key) and web app URL. The session itself comes from Google Chrome.
type SupportAccount struct {
	BE    string `json:"be"`
	Email string `json:"email"`
	FE    string `json:"fe,omitempty"`
}

// ProfileEnv is one env of one profile: the clinic the support account switches into. BE may
// override the support account's base URL. Empty string = unset.
type ProfileEnv struct {
	ClinicUID string `json:"clinicUid,omitempty"`
	BE        string `json:"be,omitempty"`
}

// CopilotConfig holds the Copilot BE accounts and clinics.
type CopilotConfig struct {
	// Support is the support account per env; required for every env a profile is used in.
	Support  map[Env]SupportAccount        `json:"support,omitempty"`
	Profiles map[string]map[Env]ProfileEnv `json:"profiles,omitempty"`
	// SessionCache persists sessions to disk (default true); false = in-memory only.
	SessionCache *bool `json:"sessionCache,omitempty"`
}

// UipathOAuth is the client-credentials block. TokenURL falls back to a guess derived from
// OrchestratorURL (…/identity_/connect/token) when empty.
type UipathOAuth struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
	TokenURL     string `json:"tokenUrl,omitempty"`
	Scope        string `json:"scope,omitempty"`
}

// UipathConfig is the UiPath Orchestrator block. At least one of Bearer / OAuth is present
// (validated). OAuth is tried first when present; Bearer is also the runtime fallback if the
// OAuth token request fails. Empty string / nil map entry = unset.
type UipathConfig struct {
	OrchestratorURL string         `json:"orchestratorUrl"`
	Bearer          string         `json:"bearer,omitempty"`
	OAuth           *UipathOAuth   `json:"oauth,omitempty"`
	FolderPath      string         `json:"folderPath,omitempty"`
	FolderPathByEnv map[Env]string `json:"folderPathByEnv,omitempty"`
	// FolderIDByEnv: numeric UiPath folder ids (OrganizationUnitId) per env, used by the queue
	// endpoints, which the tenant addresses by org-unit id rather than folder path. Optional —
	// defaults come from reference (prod 231517 / pre_prod 434039).
	FolderIDByEnv map[Env]string `json:"folderIdByEnv,omitempty"`
	// Extra fields used ONLY by build_queue_item (optional for analyze-only setups).
	QueueURL         string         `json:"queueUrl,omitempty"`
	AddQueueItemPath string         `json:"addQueueItemPath,omitempty"`
	ServerURLByEnv   map[Env]string `json:"serverUrlByEnv,omitempty"`
}

// ApexFile is the raw apex block. Every field is optional in the file: ResolveApex fills
// apiUrl/username/password from APEX_API_URL / APEX_USER_NAME / APEX_PASSWORD.
type ApexFile struct {
	APIURL   string `json:"apiUrl,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	// FolderByEnv is the folder NAME per env; resolved to the X-Folder-Id uuid at runtime.
	FolderByEnv map[Env]string `json:"folderByEnv,omitempty"`
	// ServerURLByEnv / QueueURL are the write guard: specific_content.serverURL / queueUrl must
	// equal these (fails closed when unset).
	ServerURLByEnv map[Env]string `json:"serverUrlByEnv,omitempty"`
	QueueURL       string         `json:"queueUrl,omitempty"`
}

// FeedbackFile is the raw feedback block.
type FeedbackFile struct {
	Enabled       *bool  `json:"enabled,omitempty"`
	RepositoryURL string `json:"repositoryUrl,omitempty"`
}

// ApexSource says where a resolved Apex field came from.
type ApexSource string

const (
	SourceConfig ApexSource = "config"
	SourceEnv    ApexSource = "env"
)

// ApexSources records the origin of each credential field.
type ApexSources struct {
	APIURL   ApexSource
	Username ApexSource
	Password ApexSource
}

// ApexConfig is the resolved Apex settings.
type ApexConfig struct {
	APIURL         string // no trailing slash
	Username       string
	Password       string
	FolderByEnv    map[Env]string // always has both envs
	ServerURLByEnv map[Env]string // only envs that are set
	QueueURL       string         // "" when unset
	Sources        ApexSources
}

// EnvAuth is the resolved clinic session of one profile in one env.
type EnvAuth struct {
	BE        string
	Email     string
	FE        string // "" = the env's default web app
	ClinicUID string
}

// FeedbackConfig is the on-failure feedback setting. RepositoryURL is "" unless configured
// (the feedback layer supplies the default repo).
type FeedbackConfig struct {
	Enabled       bool
	RepositoryURL string
}

// ApexMissing names one Apex field neither the file nor the environment supplied.
type ApexMissing struct{ Field, EnvVar string }

// ApexNotConfiguredError is Expected: an unconfigured server is user state, not a bug here.
type ApexNotConfiguredError struct {
	shared.ExpectedError
	// Missing names the fields neither the file nor the environment supplied.
	Missing []string
	// Partial: some, but not all, of the fields are set (a half-finished setup, as opposed to
	// Apex simply not being used) — `doctor` flags only that case.
	Partial bool
}
