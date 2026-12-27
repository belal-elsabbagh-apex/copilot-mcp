# Changelog

All notable changes to this project are documented here. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [5.0.3] - 2026-12-27

### Fixed

- `get_order` no longer guesses a document link for a prod order that carries no url from Copilot. 5.0.2 built one from
  the profile name, but prod folders are named differently (`chccc-bucket`, `hassankafri`), so it would have been broken.

## [5.0.2] - 2026-12-27

5.0.1 was tagged but never published: its package check gave up on the server after 2 seconds.

### Changed

- The config template (`get_config_guide`), the example config and the README use the private Copilot BE hosts:
  `prod-be-batch-internal`, `pre-prod-be-batch-internal` (`prod-be-internal` and `pre-prod-copilotbeinternal` serve the
  same backends). They answer only on the Apex VPN.

### Fixed

- Document links on `get_order` no longer depend on the BE host name, so pre-prod orders keep them on the private hosts.
  The url Copilot stamped on the order wins; an order without one uses the env's CDN host, now in prod too.

### Upgrading

- **Change your own config before 2026-12-28 20:00 Cairo time.** The public hosts (`be.prod`, `prod-be-batch`,
  `be.pre-prod`, `pre-prod-be-batch`, all under `ehrcopilotbe.com`) are deleted then. Set `copilot.support.<env>.be` and
  every `serverUrlByEnv` to the `-internal` hosts; the server picks the edit up on the next call.

## [5.0.0] - 2026-12-22

### Changed

- **Breaking: the Copilot session comes only from your own Google Chrome** (macOS only). A new Copilot sign-in now
  invalidates the previous one, so the server never signs in: it reads the access-token cookie of the newest sign-in
  from your Chrome profiles and switches it into the profile's clinic. Expect one Keychain prompt ("Chrome Safe
  Storage") per server process, and give the app that runs the server Full Disk Access if macOS refuses the read.
- **Breaking: every profile env is a `clinicUid`.** `copilot.support.<env>` is now `{ be, email, fe }`; `fe` is
  required for `pre_prod`. A profile env without `clinicUid` fails when used, with a message saying so.
- A 401 (or 403 `missing_token`) on a retried order write re-reads Chrome, switches again and retries once.
- A cached session in `sessions.json` is reused after a restart only if it came from the current Chrome sign-in;
  entries written by older versions are ignored. The file now holds switched clinic sessions only from this server,
  with no refresh token.
- `doctor` reports the Chrome sign-in per env.

### Removed

- **Breaking: `copilot-mcp login`** and its dedicated browser (`COPILOT_MCP_CHROME`); the command now prints where to
  sign in and exits non-zero.
- **Breaking: password, TOTP and refresh-token sign-in**, direct email/password profiles and the top-level
  `copilot.prod` / `copilot.pre_prod` credentials. The `password`, `totpSecret` and `ssoSlug` keys are ignored.

## [4.0.0] - 2026-12-20

### Added

- **`search_orders` `countsOnly`**: an optional boolean (default `false`). With `countsOnly: true` the tool returns the
  BE's per-folder counts (For Review, PCP Notes, Processing, Archived, with sub-buckets) for the same filter instead of
  rows, plus a top-level `resolved` when names were resolved. Passing `pageSize`, `pageNumber` or `sort` with it is an
  error.

### Changed

- **Tool, parameter and prompt descriptions and the `initialize` instructions are shorter** (about 36% fewer tokens in
  `tools/list` plus the instructions). No schema change.
- **`build_faulted_job_issue` `labels` description** now says the default is `<orchestrator>-fault`.

### Removed

- **`get_order_category_stats`**: use `search_orders` with `countsOnly: true`.
- **The job tools `get_job`, `get_job_logs`, `get_job_artifacts`, `list_jobs`, `start_job`, `stop_job`,
  `list_processes` and `list_triggers`**: use the apex-orchestrator Claude plugin for Apex job work (UiPath job reads have no replacement here). The server now
  registers 26 tools (was 35). `build_faulted_job_issue` stays and still takes `refresh`; `find_stuck_orders`
  `crossCheck` still correlates jobs.
- **The prompts `diagnose-order`, `triage-stuck-orders` and `report-faulted-jobs`.** The remaining prompts are
  `clone-and-verify-order`, `reconcile-settings`, `inspect-settings` and `send-mcp-feedback`.

## [3.6.0] - 2026-12-16

### Added

- **`copilot-mcp login --profile <name>`**: when the web app signs straight into a clinic, the command switches the SSO
  session into that profile's clinic and caches it under the profile's clinic scope.

### Fixed

- **`copilot-mcp login` timed out after a successful sign-in** when the web app keeps `refreshToken` in an HttpOnly
  cookie instead of `localStorage.user`. The login now reads the `token`/`refreshToken` cookie pair from the browser and
  checks that both carry the same clinic before caching them.

## [3.5.0] - 2026-12-10

### Added

- **Order-filter parity with the Copilot web app** (`search_orders`, `get_order_category_stats`): new `urgency`,
  `affiliate` (affiliate uids or names; the BE unions it with `referredTo`), `pending` (`auth`/`time`) and
  `referredToSources` (`internal`/`external`, the FE's "Service location") filters.
- `get_order_filter_options` also returns `orderTypes`, `urgencies` and each facility's `affiliates`
  (`name`, `affiliateUid`), and lists `N/A` among `locations`.

### Changed

- **Orders with no location now match only `locations: ["N/A"]`**, the value the FE appends; they no longer match
  every location filter (BE behaviour change). `N/A` is accepted by the location resolver.
- `orderType` and `urgency` are resolved against the account's lists (`GET /orders/types`, `GET /orders/urgency`)
  like insurances, so an unknown order type is an error instead of the BE's silent 0.
- `authStatus` accepts `pending`; `pending` and `referredToSources` are schema enums. Schema text now says `mrn` is
  an exact match, `search` is a patient-name substring, and dates are `MM-DD-YYYY` (ISO is rejected).

## [3.4.0] - 2026-12-09

### Added

- **`copilot-mcp login [--env prod|pre_prod]`**: browser SSO sign-in for support accounts (Entra SAML). It drives a
  dedicated Chrome profile over the DevTools protocol, reads the session from the web app and seeds the support-scope
  session cache. `copilot.support.<env>.password` is now optional and `ssoSlug` selects the SAML connection.
- **Session refresh.** An expired access token whose refresh token is still live is renewed with
  `GET /api/v1/physician/refresh` (header `refreshcode`) before any switch-clinic or password login.

### Changed

- When no live or renewable session exists and there is no password (or the login answers `403 SSO_REQUIRED`), the error
  is `Copilot <env> SSO session missing or expired: run \`copilot-mcp login --env <env>\``.

## [3.3.1] - 2026-12-01

### Fixed

- **Session cache no longer drops renewable sessions.** A cache rewrite dropped every entry whose access token had
  expired, even when its `refreshToken` cookie was still live, so an unrelated login wiped a session other readers
  (copilot-power-tools) could still renew without a password. An entry is now dropped only once both have expired.

## [3.3.0] - 2026-11-25

### Added

- **Support-account TOTP MFA.** Pre-prod now answers a support account's login with 403 `SUPPORT_MFA_REQUIRED`. With
  `copilot.support.<env>.totpSecret` (base32, optional) set, the login computes the code (RFC 6238, `crypto/hmac`) and
  completes `POST /support/mfa/verify`. Enroll mode, a missing secret and any verify 4xx are refused with a clear
  error and are never retried. The contract is read from the pre-prod web app bundle and has not been exercised
  against a live support login.

## [3.2.0] - 2026-11-18

### Added

- **`get_order_filter_options`** (`env`, `profile`): the location and insurance names and the speciality -> facility tree the
  Copilot UI offers, i.e. the values the `search_orders` / `get_order_category_stats` filters resolve against.
- **`specialities` filter** on `search_orders` and `get_order_category_stats`: a speciality expands to every
  referred facility under it (the BE has no speciality param; the UI filters on those facilities too).
- **Name resolution** for `locations`, `insurances`, `specialities` and `referredTo`: a case-insensitive exact name wins, else
  the one name containing the value; no match or several is an error listing the candidates. A non-UUID
  `referredTo` value matches every facility whose name contains it; a full UUID passes through. `specialities` +
  `referredTo` intersect. `search_orders` returns `resolved` (and `get_order_category_stats` adds a top-level
  `resolved` key) saying what was sent.
  Orders with no location match every `locations` filter (BE behaviour).

### Fixed

- **`search_orders` skipped the BE's first page:** `/orders/filter` pages from 0 but the tool documents a 1-based
  `pageNumber`, so every call jumped a page ahead (rows `[]` with a non-zero total). The 1-based number is now
  converted before it is sent.

## [3.1.0] - 2026-11-16

### Added

- **`get_order_audit`** (`env`, `profile`): one page of an order's activity trail from
  `GET /api/v1/orders/{uid}/audit`, the UI's audit log and the only BE record of who edited or submitted an
  order. Optional `limit` (1-1000), `order` (`asc`/`desc`) and `cursor` (the previous page's `nextCursor`).
  Read-only; `Referral Form *` diffs carry PHI. Contract: `docs/copilot-order-audit-endpoint.md`.

## [3.0.1] - 2026-10-29

### Fixed

- **Release assets:** the raw per-platform binaries are uploaded as `copilot-mcp-linux-amd64`,
  `copilot-mcp-darwin-arm64` and `copilot-mcp-windows-amd64.exe`. The v3.0.0 release run failed because all three
  were uploaded under the same `copilot-mcp` filename, so **v3.0.0 has a tag but no release**. Use v3.0.1, which
  ships the code listed under 3.0.0 below.

## [3.0.0] - 2026-10-29

The server is rewritten from TypeScript/Bun to **Go**, with the same MCP surface (tool,
prompt and resource names, input schemas, result shapes, invariants) and still served through `npx`. Nothing to
migrate for tool callers apart from the behaviour differences listed below.

### Changed

- **Runtime:** a static Go binary (`go 1.27`, `modelcontextprotocol/go-sdk` v1.8.0 over stdio) replaces the Bun
  bundle (`dist/server.js`). The npm package's `bin/copilot-mcp.js` is now a Node-builtins-only launcher that execs
  the bundled binary from `dist/<goos>-<goarch>/`. **Only three platforms ship: linux/amd64, darwin/arm64 (Apple
  Silicon) and windows/amd64** (the launcher exits with a message on anything else, e.g. Intel Macs). Node >= 20 is
  only needed to run the launcher; Go 1.27 only to develop. The tarball is ~13 MB (v2.0.0's JS tarball was 174 KB):
  each Go binary carries its own runtime, and `npx` caches it once per version. The install paths are unchanged:
  `npx -y https://github.com/belal-elsabbagh-apex/copilot-mcp/releases/latest/download/copilot-mcp.tgz` (or
  `…/releases/download/vX.Y.Z/copilot-mcp.tgz`) and the `.mcpb`; releases additionally attach the raw binaries.
- **No registry.** The package is not published to any npm registry: `package.json` is `"private": true`, the
  repo's `.npmrc` and the GitHub Packages publish step are gone, and `npx` runs the release-asset URL directly
  (no token needed). v2.0.0's GitHub Packages install path no longer exists.
- **Tooling follows referral-router:** `make check` is the single gate (vet, gofmt, golangci-lint v2.15.0,
  actionlint, `go test -race`, package smoke incl. a cold `npx -y` install of the tarball over local HTTP,
  release-script self-test), run by CI (`check.yml`) and by an opt-in
  `make hooks` pre-push hook. Biome, tsconfig, Bun and lefthook are gone.
- **Releases are tag-driven with no version bump:** `make release VERSION=X.Y.Z` (guards in `scripts/release.sh`,
  including a required `CHANGELOG.md` entry) pushes the tag; `release.yml` gates, cross-builds, stamps the tag's
  version into `package.json`/`manifest.json`, builds the three binaries and creates the GitHub release with
  `copilot-mcp.tgz`, the version-stamped tarball, `copilot-mcp.mcpb` and the raw binaries (it refuses a tag that is
  not on `origin/main`; a `-` in the version makes a GitHub prerelease). The server version
  (`serverInfo.version`) is the git tag without the leading `v` (`-X main.version`, e.g. `2.1.0`), passed
  explicitly in the release build.
- `manifest.json` now launches `bin/copilot-mcp.js` and lists `list_clinics`, so its tool list matches the 33 tools
  the server registers.
- Project guidance is rewritten for Go: `CLAUDE.md`, `.claude/rules/*`, a new `.claude/skills/go-style/` skill and
  `docs/concurrency-and-caching.md`.

### Added

- **Persistent terminal-job caches.** Reads of settled jobs are cached in memory **and on disk**, so they survive
  restarts: Apex artifact listing + parsed `job.log`, UiPath RobotLogs, and (new) UiPath terminal job detail. An
  entry is stored only when a live read in the same call shows the job terminal and settled (ended 5+ minutes ago;
  15 for Apex `cancelled`/`lost`/`timed_out`); errors, not-found and non-terminal jobs are never stored; keys include
  the upstream URL and resolved folder id; write paths and fetch-first guards never read through a cache.
  **Job logs and outputs are PHI and now persist on disk** under the user cache dir (`~/.cache/copilot-mcp/`, or
  `$XDG_CACHE_HOME` / the directory of `COPILOT_MCP_CACHE`): `cache/{apex,uipath-logs,uipath-jobs}/` — directories
  `0700`, files `0600`, filenames are key hashes; the same protection as the artifacts directory, bounded to
  512 MiB per namespace and 30 days. `"copilot.sessionCache": false` disables all disk persistence.
- **`refresh: boolean`** on `get_job`, `get_job_logs`, `build_faulted_job_issue` and `get_job_artifacts`: on the first
  three it bypasses the cache read and re-stores the fresh result. `get_job_artifacts` never reads a cache (it
  always lists live), so there `refresh` only re-downloads files even when the sidecar matches. Use it when a cached
  terminal job looks stale; a cached UiPath job detail reports `ProcessVersion` / `RobotName` as of the moment it
  was cached.
- **Persisted credentials:** the Apex JWT and UiPath OAuth token are stored like the Copilot session cache
  (`tokens/`, `0600`, keyed by a hash of the account identity, never the secret), so a restart reuses them instead of
  logging in again; a 401 drops them from disk.
- **Per-sweep Apex queue memo:** `find_stuck_orders` lists an Apex folder's queues once per sweep instead of once per
  order.
- **Bounded concurrency:** UiPath per-job fan-outs use a worker pool of 8 (no chunk barriers); Apex data GETs are
  capped at 8 in flight; settings crawls at 8 per client; `find_stuck_orders` cross-checks 4 orders at a time and
  prefetches 4 pages; Apex paging fetches pages 2..N in a window of 4; `find_clone_candidates` prefetches 2 pages.
  Independent calls now run together (`get_order` order ‖ documents, `build_queue_item` order ‖ owner email,
  `plan_settings_sync` payer maps ‖ crawls, Apex `list_triggers`, the UiPath faults builder). Results keep input
  order and one item's failure stays isolated. Writes, the mint sequence and `apply_settings_sync` stay sequential
  and are never retried.
- **Single-flight logins and tokens:** concurrent cold calls share one Copilot BE login (every scope, including the
  clinic-less support login shared with `list_clinics` — protecting the 10 logins / 15 min budget), one Apex login,
  one UiPath OAuth token request.
- **Shared 429 pause:** a UiPath 429 pauses all UiPath traffic until `Retry-After` instead of each request
  sleeping independently; shared per-host HTTP transports with raised idle-connection limits.
- **Artifact skip-if-present:** `get_job_artifacts` `download` skips a file already on disk when a hidden sidecar
  `.<name>.meta.json` matches the freshly listed artifact id and size; downloads stream to disk via a temp file, so a
  failed download never leaves a partial file under the real name.

### Behaviour differences

Only what a caller of the server can observe; the tool/prompt/resource names, schemas and result keys are unchanged.

- **Unknown tool arguments are rejected** (`additionalProperties: false`); the TS server silently stripped them.
- **Validation error wording differs.** Invalid tool input still returns an `isError` text result, but reads
  `validating "arguments": …` instead of zod's text; prompt argument errors keep the `-32602` code with simpler
  wording; `pull_queue_item`'s `url` is validated in the handler (`Invalid arguments for tool pull_queue_item: url:
  Invalid url`), and an explicit empty-string `url` is treated as absent. Prompt arguments no longer list
  `required: false`.
- **Config validation messages** keep zod's wording but "not valid JSON" now quotes Go's parser text; unknown config
  keys are ignored.
- **Profile names are sorted** in the "available:" list of the unknown-profile error (the TS used file order).
- **`resources/list` is sorted by URI**, and lists one static resource per portal in addition to the template. The
  set and contents are identical.
- **Portal resource URIs are percent-decoded:** `copilot://reference/portal/OPTUM%20CARE%20NETWORK` now resolves
  (the TS returned `unknown portal`).
- **Legacy split config files** are looked up in `<cwd>/.local` when `COPILOT_MCP_LOCAL_DIR` is unset (the TS looked
  next to the package source); `COPILOT_MCP_LOCAL_DIR` is read per call.
- **JSON object key order:** where the TS order was incidental, keys now come out sorted — `build_queue_item`
  `meta`, queue-item `specificContent`, a log row's `raw.custom`, query-string order. Order that was wire-visible is
  preserved (log digest level counts, `details.output` fields, orchestrators resource, `callbackContext`).
- **`list_clinics`** orders by lower-cased byte order, not locale collation (accented names may order differently).
- **NPI values are always strings** in output (`search_orders` `referredTo.npi`, settings NPI fields): a numeric BE
  NPI is converted to its exact decimal string, where the TS passed the number through. Intentional.
- **Dates:** order dates are parsed with a fixed set of common layouts (ISO, `M/D/YYYY`, `M-D-YYYY`, `M/D/YY` with
  V8's two-digit-year rule 00–49 → 20xx / 50–99 → 19xx, and common month-name forms) rather than V8's legacy
  `Date` parser, so an exotic string V8 would accept can be rejected with `unrecognized date …`; empty input yields
  `""` (not `null`). `list_jobs` with an unparseable `since` returns an expected error instead of a `RangeError`.
- **Settings:** dropped-payer warnings and all sorts are byte-wise/sorted (not insertion/UTF-16 order); a non-object
  row in a crawl envelope is dropped rather than kept with an empty name.
- **Apex:** a page fetched past an empty page can fail the whole call; `stop_job` validates the strategy before the
  fetch-first read; the fault log tail cap (4000) counts runes, not UTF-16 units.
  `DashboardLink`-based `link` fields are empty when Apex config cannot be resolved.
- **UiPath `get_job_logs`** makes one extra light `Jobs` read per id **on a cache miss only** (to obtain the live
  "settled" verdict for the store decision; it runs alongside the logs fetch). A hit makes no upstream call, so it
  also skips that read; in the faults builder a failed job read is reported only after the logs fetch has finished.
- **`find_stuck_orders`** progress ticks per order rather than per batch of 10.
- **New failure modes from explicit timeouts:** Copilot BE requests have a 5-minute ceiling and Apex requests a
  300 s response-header timeout (the TS ran under undici's equivalent default); a failed session-cache disk write is logged and no longer fails
  `Connect`.
- **Artifacts directory** now also holds the hidden `.<name>.meta.json` sidecars described above.

## [2.0.0] - 2026-10-12

One orchestrator tool surface backed by UiPath **and** Apex (the orchestrator replacing UiPath portal
by portal). Cloud-EHR decides where an order runs, so the tools look at both. Retiring UiPath later is
deleting `src/uipath/` and one enum value — no further tool renames.

### Added

- **Apex orchestrator backend** (`src/apex/`): reads (jobs, logs + digest, queues, queue items, processes,
  triggers, order → item → job correlation, fault → GitHub-issue payload) and pre-prod-only writes
  (`add_queue_item`, `delete_queue_item`, `start_job`, `stop_job`) behind the same tools as UiPath. One HTTP
  chokepoint that always sends `X-Folder-Id` and refuses any non-GET unless `env=pre_prod`.
- **`orchestrator` argument** (`uipath` | `apex`) on every job/queue-level tool.
- **`get_job_artifacts`** (Apex-only): list a job's artifacts and download `job.log`, `trace.zip`, … to
  `~/.cache/copilot-mcp/artifacts/<jobId>/` (dir mode `0700`, never inside a repo).
- **`apex` config block** (`apiUrl` = LB host, never CloudFront; `username`/`password`; optional `folderByEnv`;
  `serverUrlByEnv`/`queueUrl` write-guard limits) with an env fallback: `APEX_API_URL` / `APEX_USER_NAME` /
  `APEX_PASSWORD` for any field the file omits. MCPB installs only pass `COPILOT_MCP_CONFIG` and must use the file.
- `doctor` Apex check (config source file|env, login, both folders resolve).
- `find_stuck_orders` verdict `job-never-started` (Apex job failed before any worker claimed it) and
  cross-backend correlation using the latest attempt.
- Resource `copilot://reference/orchestrators`; Apex entries in `safety-rules` and `config-guide`.

### Changed

- **BREAKING — argument renames:** `jobKey`/`jobKeys` → `jobId`/`jobIds` (`get_job`, `get_job_logs`, `build_faulted_job_issue`);
  `releaseKey` → `processId` and `inputArguments` → `input` (`start_job`); `queueName` / `queueDefId`
  (`list_queue_items`) and `queueName` (`add_queue_item`) → `queue`; `queueDefinitionId` (`list_triggers`) →
  `queueId`; `txnId` → `itemId` (`delete_queue_item`, `pull_queue_item`; Apex also takes `queueId`);
  `crossCheckUipath` → `crossCheck` (`find_stuck_orders`).
- **BREAKING — `orchestrator` is required** on `list_jobs`, `get_job`, `get_job_logs`, `build_faulted_job_issue`,
  `list_queues`, `list_queue_items`, `pull_queue_item`, `list_processes`, `list_triggers`, `build_queue_item`,
  `add_queue_item`, `delete_queue_item`, `start_job`, `stop_job`; optional on `find_order_queue_items` and
  `find_stuck_orders` (omitted = every registered backend; `folder` only with an explicit `orchestrator`).
- **BREAKING — output shapes:** every orchestrator tool returns `{ orchestrator, env, … }`; jobs, queue items,
  queues, processes and triggers are backend-neutral cores with backend-specific fields under `details`
  (`get_job.job` is a `JobCore`); `find_order_queue_items` `jobKeys` → `jobIds: { uipath?, apex? }`;
  `find_stuck_orders` per-order `uipath` → `orchestrator`; `get_job_logs` `videoUrl` → `video` (a url on UiPath, an
  artifact reference on Apex); `jobDeepLinkBase` is gone — every job carries its own `link`. UiPath `state`
  values and UiPath fault signatures are unchanged; Apex statuses map onto the same vocabulary (`rawState`
  keeps the original).
- **BREAKING —** prompt `report-faulted-uipath-jobs` → `report-faulted-jobs` (adds `orchestrator`); other prompts
  that call changed tools use the new argument names. Resource `copilot://reference/uipath-folders` →
  `copilot://reference/orchestrators`.
- Generic code moved out of `src/uipath/` into `src/orchestrator/` (log digest/semantics, safety guard, fault
  normalization, canonical queue-item content) and `src/shared/` (`rateLimitDelayMs`, `ExpectedError`).
  UiPath `build_queue_item` output is unchanged, except that the unresolved-automationId warning no longer says "UiPath" and the UiPath config check (`queueUrl`, `addQueueItemPath`, `folderPath`) now runs after the order fetch (same message).
- The `server.ts` header comment's tool list is re-synced with the registered tools.
- `find_order_queue_items` with an explicit `orchestrator` now reports that backend's failure in
  `searchErrors` with `count: 0` instead of failing the call; `list_queue_items` on a queue id outside the
  portal registry reports the queue's own name instead of an empty `queueName`; the `doctor` Apex login
  check names no account.

### Removed

- The old UiPath-only argument names and output fields listed above (no aliases),
  `copilot://reference/uipath-folders`, and the `report-faulted-uipath-jobs` prompt name.

## [1.33.1] - 2026-09-09

### Fixed

- Docs and the `doctor` tool description had not caught up to v1.33.0's support-account auth
  and session caching. `README.md`'s Configuration section, tool table, and tool count;
  `CLAUDE.md`'s architecture/invariants (the `resolveCreds` helper it described no longer
  exists — `config.ts` now exposes `resolveAuth`/`resolveSupport`; `session.ts` was missing
  from the module list); and `.claude/rules/env-profile-required.md` (same stale
  `resolveCreds` reference, missing the `list_clinics` env-without-profile carve-out) are all
  brought current. The `doctor` tool's own MCP-visible description undercounted its checks —
  it now names all three probes per env (auth, the `/orders/locations` clinic-scope
  fingerprint, UiPath folder reachability), not just two.
- `copilot-mcp.config.example.json` now consistently uses `clinicUid` (support-account auth)
  for every shipped profile's `prod` entry instead of mixing it with a leftover direct-login
  example, matching the support-account model that's actually required for prod.

## [1.33.0] - 2026-09-07

### Added

- **Support-account auth for the Copilot BE, with session caching.** Prod has moved to a
  single support account that logs in once and then `POST /support/switch-clinic`es into
  each clinic's scope — the old one-login-per-account model 403'd every prod
  `/orders/filter` call with `E4003 insufficient_authority`. `src/copilot/session.ts` is
  now the single chokepoint (`connect(env, profile)`) for both auth modes: **support**
  (an env entry carrying `clinicUid` — credentials come from the new `copilot.support.<env>`
  config block) and **direct** (the pre-existing per-account `be`/`email`/`password` login,
  unchanged behavior). An existing config with no `clinicUid` anywhere keeps working
  untouched; opting an env into support-account auth is a config-only change.
- **New `list_clinics` tool** — lists every clinic the configured support account can
  switch into (`clinicUid`, name, last-active, owner email, and the config profile already
  mapped to it, if any). Takes only `env` (no `profile` — it's what produces the
  profile → clinicUid mapping), the one documented carve-out from the "every Copilot tool
  needs env + profile" rule.
- **Session caching** — authenticated sessions (cookies + JWT) are cached in memory and,
  by default, on disk at `~/.cache/copilot-mcp/sessions.json` (mode `0600`;
  `COPILOT_MCP_CACHE` overrides the path, `copilot.sessionCache: false` disables disk
  persistence). Keyed by env/BE/email/scope, single-flighted so concurrent tool calls
  never double-login, and TTL-aware from the JWT's own expiry claim — this is what keeps
  the support account's 10-logins-per-15-minutes budget from being burned by every server
  restart.
- `doctor` now runs three probes per env instead of two: auth, a clinic-scope fingerprint
  (`GET /orders/locations`, which differs per clinic and is the cheap proof a support
  session really landed on the intended tenant), and the existing UiPath folder check.
- `get_login_token` now reports `mode`, `clinicUid`, and `activeClinicId` alongside the
  token, and reuses a cached session instead of always logging in.

### Fixed

- The on-disk session cache path now honors `$XDG_CACHE_HOME` only when it is an absolute
  path, per the XDG Base Directory spec — a relative or empty value falls back to
  `~/.cache` instead of producing a path resolved against the current working directory.

## [1.32.0] - 2026-09-07

### Added

- **RobotLogs `RawMessage` support** — `get_job_logs` gained an opt-in `includeRawFields`
  parameter (benchmarked live at ~3x the response size on real jobs, so off by default) that
  parses each row's `RawMessage` — the structured JSON UiPath's robot logger emits per log
  event, of which `Message` (the only field read until now) is just one key — into a `raw`
  object: `transactionId`, `queueName`, `processingExceptionType`/`Reason`,
  `transactionExecutionTimeSec`, `totalExecutionTimeInSeconds`, `queueItemPriority`,
  `queueItemReviewStatus`, `businessOperationId`, `activityInfo` (Debugging-log only, rarely
  present), and `custom` (any process-specific field added via Studio's Add Log Fields
  activity, returned verbatim). `get_job`'s `includeLogDigest` now always fetches `RawMessage`
  and adds a `transactionOutcome` field to the digest — the queue transaction's own exception
  classification, more reliable than the free-text-derived `exceptionType` — at negligible
  client-facing cost (benchmarked +~260 bytes flat regardless of job size, since the larger
  raw fetch never leaves the server). `build_faulted_job_issue`'s GitHub issue body now
  includes a "Queue exception" line when the job's Transaction Ended row recorded one. New
  `src/uipath/raw-message.ts` module does the parsing, ground-truthed against this org's real
  jobs: confirmed `RawMessage.transactionStatus` is unreliable (every job logs the unresolved
  .NET binding literally, never the actual status) and is deliberately never surfaced;
  `processingExceptionType` is the reliable field instead.

## [1.31.0] - 2026-09-05

### Added

- **MCP Bundle (`.mcpb`) packaging** — a `manifest.json` at the repo root (MCPB spec
  `0.3`) declares all 31 tools, the `node`/`dist/server.js` entry point, and a `config_path`
  user-config field (`file` type) that maps to `COPILOT_MCP_CONFIG`, so MCPB-supporting hosts
  (e.g. Claude for macOS/Windows) can install this server with a single file. `bun run
  mcpb:pack` stages `manifest.json` + the built `dist/` + `copilot-mcp.config.example.json`
  into `.mcpb-stage/` and packs it via the new `@anthropic-ai/mcpb` dev dependency; both CI
  and the release workflow run it, and `release.yml` now attaches `copilot-mcp.mcpb` to every
  GitHub Release alongside the existing tarballs.

## [1.30.0] - 2026-09-03

Live-payload verification of the queue item schema (`find_order_queue_items` /
`QueueItemMatch`, shipped in 1.29.0) against real production UiPath queue items
confirmed it's accurate as-is — `token` is the only redacted field, no other
secret-shaped keys turned up. The check also surfaced that `build_queue_item`'s
synthetic test payload was missing several fields every real bot-submitted payload
carries.

### Fixed

- **`build_queue_item`** now sets `ClinicNPI`, the eleven `Linked*` fields,
  `addManualFacility`, `ReferredToType`, `ReferredToOtherName`, and
  `eligibilityOtherPatientName` on the built `SpecificContent` — previously omitted
  entirely, so a test payload diverged from what the real automation submits.
  `ClinicNPI` mirrors `ProviderNPI`; `ReferredToType` mirrors the order's
  `referredFacility.type` (new field on `BeFacility`), defaulting to `"provider"`;
  the rest use the constant values observed across every live sample checked.

## [1.29.0] - 2026-09-03

`analyze_order_execution` was a server-side orchestration that fetched job detail, logs,
and video, then pre-computed a verdict, retry cadence, and heuristic commentary. That
synthesis is better done by the calling model, which can already see the order record
and reason about divergence — so this release replaces the tool with the one atomic
capability nothing else exposed (order → queue item(s) + job keys) and moves the
diagnosis logic into the `diagnose-order`/`triage-stuck-orders` prompts.

### Added

- **`find_order_queue_items`**: given an `orderUid` + `env`, returns the UiPath queue
  item(s) it flowed through and their deduped `jobKeys` — feed those straight into
  `get_job`'s `jobKeys` batch with `includeLogDigest=true`. `count === 0` means the order
  never reached UiPath; `jobKeys: []` with items present means it is queued but not yet
  picked up by a robot.
- **`find_stuck_orders`'s UiPath cross-check now bounds its per-order queue-item search**
  by the order's own BE `creationDate` (minus a 24h clock-skew/processing-lag margin,
  `queueSearchSince`) in addition to any caller-supplied `since` — the tighter (later) of
  the two wins, so an unbounded `contains(SpecificData, uid)` scan is now bounded to the
  relevant window for every stuck order, at no extra Orchestrator round trip.
- Test coverage for `uipathRequest`'s existing 429 rate-limit retry (honoring
  `Retry-After`, then giving up after `MAX_RATE_LIMIT_RETRIES` consecutive 429s) — no
  behavior change, the retry logic itself already shipped.

### Changed

- **BREAKING: queue-item matches now return the full `SpecificContent` payload**
  (`QueueItemMatch.specificContent`), deliberately, for divergence analysis — comparing
  what Copilot actually sent to UiPath against the order record. Only the JWT `token` is
  redacted (`"[redacted]"`); member/clinical fields (`MemberID`, `callbackContext`, etc.)
  are visible where they were previously stripped entirely. Also adds
  `QueueItemMatch.queueDefinitionId` (which queue — submit vs sync — the item sits in).
- **`diagnose-order` and `triage-stuck-orders` prompts now call `find_order_queue_items` +
  `get_job` directly** instead of the removed `analyze_order_execution`, and state the
  verdict/retry-cadence/divergence derivation rules inline for the model to apply.

### Removed

- **BREAKING: `analyze_order_execution` is gone.** Its correlation logic moved to
  `find_order_queue_items`; verdict/analysis-comment synthesis is no longer computed
  server-side — the calling prompt/model derives it from `get_job`'s `state`, `output`,
  `fault`, and `logDigest`. `src/copilot/analyze.ts` and `src/copilot/output-analysis.ts`
  are deleted; `isFailureLog` (still used by `get_job_logs`'s `onlyFailures` and
  `get_job`'s `includeLogDigest`) moved to the new leaf module `src/uipath/log-semantics.ts`.

## [1.28.0] - 2026-09-03

`analyze_order_execution` got materially slower in v1.27.0's queue-item correlation
(the correctness of that change was never in question — only its cost). This release
keeps that correctness and removes the added latency: a cheaper, time-bounded primary
query and one fewer serial Orchestrator round trip per job. Measured on a real
heavily-retried prod order against a live tenant: 37-50% faster end to end with the
same `jobCount`/`queueItemsScanned`, and a `since`-bounded search that actually
narrows the scan (13.4s -> 6.7s) instead of the bound being silently ignored.

### Fixed

- **`analyze_order_execution`'s `since` now actually bounds the primary queue-item
  search.** v1.27.0 threaded `since` into the recent-scan *fallback* only; the
  `contains(SpecificData, uid)` tier-1 query — the one every call actually takes —
  ran an unbounded, unindexed substring scan regardless of `since`, confirmed live:
  a non-matching order costs 2-9s per call even returning zero rows. `since` now
  joins the tier-1 `$filter` as `CreationTime gt <since>` (an indexed predicate), and
  a single-order call that matches nothing within the bound is retried once,
  unbounded, so recall is unaffected for the common case (`find_stuck_orders`'s bulk
  cross-check is unchanged — recall there was never the concern, latency was).

### Changed

- **`searchQueueItemsByOrderId`'s tier-1 query is now `$select`-projected** to the 8
  fields `confirmQueueItemMatch` actually reads, instead of the full `QueueItemDto`
  (member PHI + a JWT `token` in `SpecificContent`, still selected whole since a
  nested select nulls it, plus ~20 unused queue/exception/org-unit fields dropped) for
  every one of up to `top` (default 50) matched rows. Self-correcting if a tenant
  doesn't honor it: a query that throws or scans rows but confirms none is
  transparently re-issued with full rows (`notes` reports which happened), then falls
  back to the unprojected recent-scan on a second failure, exactly as before.
- **Job detail, robot logs (up to 500 rows — the call's largest payload), and video
  now fetch in one wave per job** (`Promise.allSettled`, keyed by the queue item's
  `ExecutorJobKey`) instead of three sequential `await`s — the logs/video legs no
  longer wait on the detail response first. Hydration batches shrink from 10 to 5
  concurrent jobs to hold total in-flight Orchestrator calls roughly steady (up to 3
  calls/job now vs. 1 before).
- **`analyze_order_execution`'s optional BE order-state enrichment (`enrichOrderState`)
  now overlaps the UiPath analysis** instead of running strictly after it — the two
  share no state, so a BE `login`+`verify` no longer adds its full round trip on top
  of the Orchestrator work.

## [1.27.0] - 2026-08-24

Correlate orders to their UiPath jobs via the queue item, not `OutputArguments`
(GitHub issue #6). A queue-consumer job carries the orderUid in neither its
`InputArguments` nor its (all-null, when faulted) `OutputArguments`, so the previous
output-based scan structurally missed exactly the faulted/still-running jobs these
tools exist to diagnose. The orderUid lives on the queue item, which links back to its
job via `ExecutorJobKey` — a 1:1 relationship that makes this a strict superset of the
old scan (which only ever saw successful jobs).

### Changed

- **`analyze_order_execution` now correlates via the order's UiPath queue item(s)**
  instead of `contains(OutputArguments, uid)`. It resolves each confirmed queue item's
  `ExecutorJobKey` to the full job, so faulted and still-running consumer jobs now get
  full diagnosis (logs, fault, digest, video). A queue item still `New` (not yet picked
  up by a robot) has no job and verdicts as `QUEUED_NOT_PICKED_UP`. Member PHI and the
  JWT `token` in the queue item are never surfaced — only `orderUid` is read from it, to
  confirm the match. New result fields: `queueItemsScanned` and `queueItemSignals`
  (PHI-safe per-item status/exception/retry hints); `candidatesScanned` is removed.
- **`find_stuck_orders`'s UiPath cross-check** derives its verdict from the queue
  item's `Status` (adding the `queued-not-picked-up` verdict), which makes
  `job-faulted`/`job-running` directly determinable rather than heuristic. The per-order
  `uipath` summary is now `{verdict, queueItemCount, queueItemStatus?,
  processingExceptionType?}` (was `{verdict, latestState?, jobCount, processNames?}`).

### Removed

- The dead `OutputArguments` correlation path: `searchJobsByOrderId`,
  `confirmJobsForOrder` (and its private `fetchJobDetailsById`) in `uipath.ts`, and the
  now-unused `outputMatchesOrder` in `output-schema.ts`. `listRecentJobs` stays (still
  used by `get_job_logs` and `doctor`).

## [1.26.0] - 2026-08-23

Follow-on to v1.25.1's TypeScript 7 migration: the `tsconfig.json` is now aligned with
Bun's TS7 template, and the node floor moves up to match what the toolchain actually
targets.

### Changed

- **BREAKING: `engines.node` is now `>=24`** (was `>=18`). The published bin is executed
  by MCP hosts under *node* via `npx`, so this is consumer-visible: a host still on node
  18/20/22 will now fail at install with `EBADENGINE`. The floor was raised rather than
  removed because dropping `engines.node` would not remove the constraint, only hide it —
  turning a clean install error into a runtime `SyntaxError`. `engines.bun` moves to
  `>=1.4.0`, matching the version all three workflows already pin.
- **`tsconfig.json` adopted Bun's TS7 bundler-mode template** — `module: "Preserve"`,
  `moduleResolution: "bundler"`, `moduleDetection: "force"`, `types: ["bun"]`, and
  `lib`/`target` at `ESNext`. `esModuleInterop` and `isolatedModules` were dropped as
  implied by `module: "Preserve"`, and `forceConsistentCasingInFileNames` as on by default.
- **`@types/node` 22 -> 26.** `bun-types` only requires `*`, so the direct `^22.20.0`
  devDependency was what pinned node typings two majors behind the runtime, leaving node
  24/26 APIs untyped. `bun install` could not correct it on its own — `bun.lock` kept
  22.20.0 because `*` was satisfied.

### Fixed

- **`include: ["src/**/*.ts"]` restored.** Without it, `allowJs` pulled the 0.5 MB minified
  `dist/server.js` into the program, so every typecheck parsed its own build output.
- **Strictness flags restored** that the generic template does not carry:
  `exactOptionalPropertyTypes` (documented in CLAUDE.md as part of this project's
  contract), `noImplicitReturns`, `allowUnreachableCode: false`, and
  `allowUnusedLabels: false`. All four pass with zero errors, so their absence was a
  silent loosening rather than a deliberate one. Dead `jsx`/`allowJs` options dropped —
  there is no JSX and no `.js` in `src/`.

### Added

- **CI now runs the built bundle under node**, pinned to the `engines.node` floor: a
  `setup-node` step plus a JSON-RPC `initialize` smoke check against `dist/server.js`.
  All three workflows were bun-only, so the shipped artifact — the thing `npx` actually
  executes — had never once been run by CI on the runtime it targets.

## [1.25.1] - 2026-08-23

No runtime changes — v1.25.0's code ships as-is. This release exists because
v1.25.0's publish workflow never produced a package: CI and Publish both died with a
4 GB heap OOM in `tsc --noEmit`.

### Fixed

- **`bun.lock` is now committed** (it was in `.gitignore`). CI therefore had no
  lockfile at all, so `bun install --frozen-lockfile` failed on every run and the
  `|| bun install` fallback silently re-resolved every `^` range to whatever was
  newest on npm. `@types/bun@1.4.0` landed that way — enough extra type surface to
  push `tsc` past the runner's 4 GB heap, while local installs stayed on the 1.3.14
  the lockfile had always intended. Local and CI now install the same tree.
- **The `|| bun install` fallback is gone** from all three workflows. A lockfile
  mismatch is now a loud failure instead of a silent re-resolve.

### Changed

- **TypeScript 5.9 -> 7.0.2** (the native compiler). Typecheck went from ~17 s and a
  peak near the 4 GB ceiling to ~2.8 s, so the OOM is fixed at the root rather than by
  raising a memory limit.
- **bun pinned to 1.4** in CI/publish/release (`bun-version: latest` was the other half
  of the drift) and `@types/bun` moved to `^1.4.0` to match.

## [1.25.0] - 2026-08-23

### Added

- **Progress reporting on the long-running and many-step tools.** Only two tools
  emitted `notifications/progress` before this (`create_preprod_order`, plus a
  placeholder 0/2 on `analyze_order_execution`); a 21-section settings crawl or a
  20-action sync ran silently for minutes. Two mechanisms, picked per tool by what it
  actually spends its time on:
  - **Step counters** where there is a real denominator — an optional
    `onProgress?: StepProgress` on the domain function's opts, forwarded by
    `server.ts`: `diff_settings` / `get_settings` (per catalog section, in completion
    order, reported even for a section that errored), `plan_settings_sync` (per syncer
    domain crawled), `apply_settings_sync` (per executed action),
    `find_stuck_orders` (per scanned page, then per UiPath cross-check batch),
    `get_job_logs` and `get_job` (per job key), `doctor` (per probe as it settles), and
    `find_clone_candidates` (per page).
  - **`withHeartbeat()`** for the tools that are slow because of one long round-trip
    rather than many steps — `pull_queue_item`, `list_queue_items`, `list_jobs`,
    `get_login_token`, `build_queue_item`. Reports elapsed time, not invented steps.
    No timer is created at all when the client didn't send a `progressToken`, and it
    is unref'd and always cleared, so a pending tick can neither outlive the request
    nor hold the process open.

### Changed

- **`analyze_order_execution` reports real per-job progress** instead of the fixed
  0/2 → 1/2 → 2/2 placeholder: one step per confirmed job analyzed (each job being up
  to three Orchestrator calls), with the optional order-state enrichment counted as one
  extra step so the total holds for the whole run.

## [1.24.0] - 2026-08-02

### Added

- **New `copilot://reference/account-automation-ids` resource**: real UiPath
  `automationId` values per account (`KAFRI`, `SCLC`, `OSSM`), confirmed by sampling a
  successful queue item's `SpecificContent` for every portal with a submit queue
  configured. Accounts with no successful job yet (AETNA, CIGNA, IEHP, ALIGNMENT, IHH)
  are absent rather than guessed.

### Changed

- **`build_queue_item` now resolves `SpecificContent.automationId` from `profile`**
  against that new account table when the caller doesn't pass one explicitly, instead
  of always falling back to a random UUID. An explicitly-supplied `automationId` still
  wins; the random-UUID-plus-warning fallback now only applies to accounts not yet in
  the table.

## [1.23.2] - 2026-07-22

### Fixed

- **`build_queue_item` no longer fabricates `SpecificContent.automationId`.** It was
  always set to a fresh `randomUUID()`, but the field is meant to carry an
  account's real UiPath automation id (from that account's UiPath asset), not a
  client-invented value. The tool now accepts an optional `automationId`
  argument and uses it verbatim when supplied; when omitted it still falls back
  to a random UUID for backward compatibility, but the result's `notes` now
  carry a warning flagging it as a placeholder that must be replaced before
  submitting.

## [1.23.1] - 2026-07-21

### Fixed

- **`build_faulted_job_issue` no longer fails outright on a transient robot-logs
  fetch error.** A prior change made `fetchFilteredJobLogs` propagate any non-404
  error instead of swallowing it, but this tool's logs fetch wasn't updated to
  catch per-item errors like its sibling batch paths (`get_job`, `analyze.ts`) —
  so a genuinely faulted job with a flaky logs fetch discarded an otherwise-valid
  job lookup. The logs fetch is now isolated in its own try/catch and degrades to
  a `logsError` field (issue still built from the job alone) instead of rejecting
  the whole call.

### Changed

- **Deduplicated the 403 `missing_token` session-refresh retry** (previously
  hand-copied in three places: `mirror.ts`'s PUTs, its note-upload POST, and
  `copilot-client.ts`'s `submitOrder`) into one shared `reqWithRefresh` helper.
- **`find_stuck_orders`'s `crossCheckUipath` cross-check now batches its
  Orchestrator lookups** (`chunk(10)` + `Promise.allSettled`, the same shape
  `uipath.ts` already uses for job batches) instead of awaiting one order at a
  time — latency no longer scales linearly with the number of stuck orders found.
- **`diff_settings`/`get_settings` fetch every catalog section concurrently**
  instead of one at a time; same for the orders and specialities tree crawls
  (`settings/orders.ts`, `settings/specialities.ts`) — each order type's/
  speciality's GET is independent, so they no longer pay each round-trip in turn.
- **`copilot-client.ts`'s `req()` now reuses `shared/util.ts`'s `safeJsonParse`**
  instead of a hand-rolled JSON/raw-text fallback that disagreed with `uipath.ts`
  on how an empty response body is represented (`""` vs `undefined`).
- **`queue-item.ts`'s `toMDY` is now a thin wrapper around `copilot-client.ts`'s
  `toMDY`** instead of a second, independently-drifting copy of the same
  date-parsing rules.
- **`mintPreprodOrder` reports progress via an optional `onProgress` callback**,
  wired to `reportProgress` in `create_preprod_order`'s handler — a caller
  watching a mint that's mid-retry (up to 6 `/process` attempts, 5s apart) now
  sees live progress instead of nothing until the tool returns.

## [1.23.0] - 2026-07-21

### Changed

- **Trimmed avoidable repetition out of several large, multi-row tool responses**,
  found by auditing real transcripts for GET-type calls returning many same-shaped
  elements:
  - **`list_jobs`/`get_job`/`start_job`**: rows no longer carry a per-row `deepLink`
    (a full Orchestrator URL differing only by the row's own `key` — measured at
    36.5% of one real 57-row `list_jobs` payload). Each call now returns a single
    top-level `jobDeepLinkBase` (a `"{key}"`-templated URL); build a job's link by
    substituting its `key` into that template. **Breaking**: `deepLink` is no
    longer present on job rows.
  - **`search_orders`**: a row no longer repeats `insurance`/`orderType` when the
    request already filtered to exactly one value for that dimension — restating
    the filter the caller just supplied added no information. Still included when
    that dimension is unfiltered or matches multiple values, since then per-row
    values can differ. **Breaking**: `insurance`/`orderType` may now be absent from
    a row.
  - **`analyze_order_execution`/`get_job`'s `logDigest.failures`**: the underlying
    failure-language heuristic (`isFailureLog`) now only scans the first 200
    characters of a log message instead of the whole thing. Fixes a real false
    positive found in the audit: a job that genuinely succeeded (`result:
    SUBMITTED`) was still showing up in the digest because one log line embedded
    an entire `result.json` object, and a generic word buried past character 400
    of that blob incidentally matched — with no bearing on the actual outcome.
    Genuine short failure messages (`"ABORT: ..."`, `"Unable to find submit
    button"`, etc.) all front-load their meaning well within the new window, so
    detection of real failures is unaffected.

## [1.22.0] - 2026-07-21

### Added

- **`stop_job`**: stop (`SoftStop`, graceful) or kill (`Kill`, immediate) a running job
  in the dev-clone folder. `pre_prod`-only (schema `z.literal("pre_prod")` + domain
  assert, same pattern as `add_queue_item`/`delete_queue_item`/`start_job`) and
  fetch-first like `delete_queue_item`: resolves the caller's GUID `Key` to
  Orchestrator's numeric `Id` scoped to the pre-prod folder (so a prod job's `Key`
  resolves to nothing here), and refuses a job already `Successful`/`Faulted`/`Stopped`.

### Changed

- **UiPath HTTP errors are now typed (`UiPathApiError`: status/method/url/body)**
  instead of a bare `Error` with the status baked into the message string, and
  `uipathRequest` retries once on a 401 with a freshly-refetched token (a
  revoked/expired OAuth token now self-heals instead of failing for the rest of the
  process). `UiPathApiError` extends the existing `ExpectedError` so `classify()`
  keeps treating upstream HTTP failures as expected, not a bug in this server.
- **Stopped silently swallowing real UiPath errors as "not found."** Four read
  helpers (`fetchJobDetailsById`, `getQueueDefinitionName`, `fetchJobVideoUrl`, plus
  `fetchJobByKey`/`fetchFilteredJobLogs`) used to catch *any* error — network, auth,
  500 — and return `null`/`""`/`[]`, indistinguishable from a legitimate empty
  result. They now only swallow a genuine 404; everything else propagates.
- **Batch/best-effort call sites report per-item errors instead of losing the whole
  result.** `get_job`'s `jobKeys` batch, `get_job_logs`'s `jobKeys` batch,
  `analyze_order_execution`'s per-job log/video fetch, and `pull_queue_item`'s
  queue-name fallback lookup now attach a real failure to just the affected
  item/job (`error`/`logsError`/`videoError`/`logDigestError`/`queueNameError`)
  instead of either losing the rest of the batch or silently degrading. A single
  explicit `get_job`/`get_job_logs` lookup still fails the call normally on a real
  error, same as any other tool error.

## [1.21.0] - 2026-07-20

### Added

- **`search_orders`**: filter an account's Copilot orders by location, insurance,
  referred-to, order type, auth/upload status, MRN, free-text search, or any of 5
  date ranges, via `POST /orders/filter`. No existing tool exposed multi-dimension
  order search — `get_order` is single-uid lookup, and `find_stuck_orders` /
  `find_clone_candidates` only scan pages unfiltered-by-dimension. READ-ONLY, returns
  slim non-PHI rows (no `patient` field), matching the existing bulk-tool convention
  rather than `get_order`'s full-detail-with-patient shape. Defaults to
  `type='Outbound Referral'`, `pageSize=100`, `pageNumber=1`.
- **`get_order_category_stats`**: cheap per-folder order counts (For Review, PCP
  Notes, Processing, Archived) for a given filter, via `POST /orders/category/stats`
  — same filter dimensions as `search_orders`, no pagination.

### Changed

- **Consolidated the `/orders/filter` request-building + pagination logic**, which
  had been duplicated independently three times (`copilot-client.ts`'s
  `fetchOrder`/`verify`, `sweep.ts`'s `findStuckOrders`, and `find_clone_candidates`
  in `server.ts`, each with its own local order-row interface), into shared
  `filterOrders()`/`categoryStats()` helpers in `copilot-client.ts`. Adding the two
  new tools was the trigger; no behavior change to the four existing call sites.

## [1.20.0] - 2026-07-20

### Changed

- **BREAKING: settings-catalog `group` renamed to `tags` (many-to-many)** across the five
  settings tools (`diff_settings`, `get_settings`, `plan_settings_sync`, `apply_settings_sync`:
  `groups` param → `tags`; `list_setting_sections`: `group` param → `tag`) and their response
  shapes (`sections[].group` → `sections[].tags`, `{groups}` → `{tags}`). `group` was never a
  live Copilot API concept — a static one-to-one categorization invented when the catalog was
  reverse-engineered from a HAR capture. `tags: string[]` lets a section belong to more than
  one category; every section still carries exactly the one tag it had before, in a 1-element
  array — no section was re-tagged in this pass. Filtering is now OR-across-requested-tags.

## [1.19.5] - 2026-07-20

### Fixed

- **`list_queue_items` was failing on every call** with a UiPath 400 (`Could not find
  a property named 'Name' on type ... QueueItemDto`). Combining an outer `$select`
  with the bare `$expand=QueueDefinition,Robot` this endpoint requires triggered the
  error; `getQueueItem` already avoided `$select` for the same reason. Dropped
  `$select` from `listQueueItems` — `toQueueItem` only reads the fields it needs, so
  fetching the full object costs nothing downstream.

## [1.19.4] - 2026-07-20

### Changed

- **`copilot/settings.ts` split into a `copilot/settings/` directory**, one file per catalog
  section (`sections/`) implementing a unified `SettingsSection` interface, assembled by
  `catalog.ts`. Write/sync behavior is now pluggable via a `SectionSyncer` interface
  (`types.ts`) that a section attaches via an optional `sync` field, replacing the previous
  hardcoded section-key arrays in the plan/apply dispatch — `specialities.ts` and `orders.ts`
  are the two current syncer implementations, each owning its own crawl + plan logic and
  sharing nothing but the interface. Internal only: no tool behavior, schema, or output shape
  changed.

## [1.19.3] - 2026-07-20

### Added

- **`plan_settings_sync` now audits per-facility payer-link drift** (#4, partial).
  The additive create/merge sync never inspects a facility/provider that already
  exists (matched by name) in both envs, so payer-link drift on it was invisible.
  A new `payerLinkFindings` array reports, per shared facility/provider: payer
  names linked only in pre-prod, only in prod, or a `payerUid` that resolves to
  no payer at all in that env (a dangling reference). Matched by payer NAME,
  never by payerUid — payer uids are per-env and never expected to match.
  Audit-only: nothing here writes anything, since reconciling an existing
  facility's links would mean modifying (not adding to) pre-prod settings,
  outside sync's additive-only contract. Does not yet disambiguate multiple
  facilities sharing the same name within one speciality — a pre-existing gap
  in the name-matching `planSpecialitySync` already uses.

## [1.19.2] - 2026-07-20

### Fixed

- **`plan_settings_sync`/`apply_settings_sync`: exact-string facility/provider name
  matching missed same-NPI duplicates, causing merge actions to 400** (#3, partial).
  A prod-only facility/provider is now checked against a tenant-wide index of every
  NPI already present in pre-prod (any order type, any speciality) before being added
  to a merge body — a same-NPI record under a different name/casing or a different
  speciality is dropped with a warning instead of silently duplicated (verified live:
  `Medical Supplies -> DME`'s `Verio Healthcare Inc - DME` / `VERIO HEALTHCARE INC -
  DME` collision no longer 400s). This does not yet cover records where pre-prod's own
  row carries no NPI at all — that needs fuzzy name matching and is being scoped
  separately given the risk of conflating two distinct providers.

## [1.19.1] - 2026-07-20

### Fixed

- **`apply_settings_sync`: every planned specialities create/merge action 400'd** (#2).
  The write bodies carried two GET-only fields the BE's write schema rejects —
  `source` (confirmed live: `POST .../specialities` 400'd with `"referredFacilities[0].
  source" is not allowed` until stripped) and `specialityName` (each facility/provider
  row's echo of its parent speciality's name, per a captured HAR of the Settings UI's
  edit-specialty PUT). Both are now stripped from create bodies and from the
  existing-item side of a merge (which previously wasn't cleaned at all).

## [1.19.0] - 2026-07-19

### Removed

- **`clone_order` tool** — it bundled prod-order extraction, best-effort facility
  remapping, and minting into one opaque call with no way to inspect or
  intervene when a cross-env reference didn't resolve. Replaced by the
  `clone-and-verify-order` prompt (see below). The config's per-prodUid
  `overrides` feature (and the legacy split `overrides.json` file) is removed
  along with it — nothing consumed it once the automated remap layer was gone.

### Added

- **`submit_preprod_order` tool** — submitting a pre-prod order sitting at
  forReview is now its own explicit, separate write (only `clone_order` could
  submit before). Always requires explicit user authorization.
- **`create_preprod_order` now returns `processMessage`** — the last
  `/process` response's message, so an order that doesn't reach forReview
  explains why (e.g. a missing reference) instead of just showing a bare status.

### Changed

- **`clone-and-verify-order` prompt rewritten** to chain `find_clone_candidates`
  → `get_order` → `create_preprod_order`, letting the agent resolve prod → pre-prod
  references itself via `get_settings`/`diff_settings` rather than an automated
  NPI/name matcher. On a failed or stuck mint, it diagnoses (via
  `list_setting_sections`/`diff_settings`/`plan_settings_sync`) and reports a
  proposed fix — it never applies one automatically.

## [1.18.0] - 2026-07-16

### Added

- **Optional OAuth (client-credentials) auth for UiPath Orchestrator**, alongside
  the existing static bearer/PAT. Configure `uipath.oauth` (`clientId` +
  `clientSecret`, plus optional `tokenUrl`/`scope`) to have the server fetch and
  cache an access token instead of using a long-lived PAT. `uipath.bearer` is now
  optional — at least one of `bearer`/`oauth` is required — and doubles as the
  runtime fallback if OAuth is unconfigured or its token request fails. `tokenUrl`
  is guessed from `orchestratorUrl` when omitted. `doctor` now reports which auth
  mode (`oauth`/`bearer`) is active per env.

## [1.17.0] - 2026-07-15

### Added

- **`get_job_logs` and `get_job` can now batch by `jobKeys` (up to 25)** — pass an
  array instead of a single `jobKey` to diagnose many jobs (e.g. every job a
  `list_jobs` scan just returned) in one MCP call instead of looping one call per
  job. RobotLogs has no server-side way to combine multiple `JobKey`s (`in`/`or`
  silently return wrong/empty results rather than erroring — confirmed live), so a
  batch still issues one HTTP call per job under bounded concurrency; what this
  collapses is MCP round-trips, not HTTP calls. Single-`jobKey` calls keep their
  exact existing response shape.
- **`list_jobs`/`get_job` now include `robotName`/`processVersion`**, and
  `list_queue_items`/`pull_queue_item` now include `robotName` and a corrected,
  always-current queue `name` — all via OData `$expand` folded into the existing
  query (same HTTP call count, richer response). The queue item's own `Name` field
  can be empty/stale after a queue rename; the expanded `QueueDefinition.Name` is
  authoritative.

### Changed

- **`list_triggers` now sends an explicit `$select`** instead of fetching every
  `ProcessSchedules` field (cron internals, `MachineRobots`, `Tags`, …), shrinking
  the response for the same single call.



### Added

- **Live config reload** — the config file is now re-read automatically when it
  changes on disk (checked cheaply via file mtime on every call) instead of being
  cached in memory forever after the first successful load, so editing credentials,
  profiles, or overrides takes effect on the next tool call with no server restart.
  The server sends an MCP `notifications/message` each time a reload happens. An
  edit that fails validation fails closed (throws, matching a cold-start error)
  rather than silently continuing to serve stale credentials.

### Changed

- **Default config filename is now `copilot-mcp.config.json`** (used when
  `COPILOT_MCP_CONFIG` isn't set), so it's obviously this server's config rather than
  a generic `config.local.json`. The old `config.local.json` name still works as a
  fallback (with a one-time warning) so existing setups aren't broken.

## [1.15.0] - 2026-07-12

### Changed

- **`get_settings` curates by default** — `normalized` now defaults to `true` (the same
  UID/timestamp/per-section noise-stripping `diff_settings` already applies). Pass
  `normalized: false` for the raw payload with real UIDs/timestamps visible.
- **`get_job_logs` truncates long messages by default** — each `Message` is capped at 400
  chars (reusing the log digest's cap) unless `fullMessages: true` is passed for the
  untruncated text (e.g. a complete stack trace).

### Fixed

- **`build_queue_item` no longer leaks a live Orchestrator bearer token.** Its `curl` field
  re-serialized the full ~40-field payload a second time *and* embedded the live
  `uipath.bearer` token in plaintext inside the tool result — i.e. into the model's
  context/conversation transcript. `curl` is removed; the response now carries
  `meta.postUrl`/`meta.folderPath` plus a note on submitting the payload with your own token.

## [1.14.0] - 2026-07-09

### Added

- **Condensed log digest for failure diagnosis** (`src/uipath/log-digest.ts`, pure) — instead
  of returning up to 500 raw robot-log lines per job, the diagnostic tools now return a
  digest: per-level counts, failure-only lines with consecutive near-duplicates collapsed
  into `{message, count, firstAt, lastAt}` (retry loops), the top inter-log stall gaps, and a
  `droppedFailures` count so truncation is never silent.
  - **`analyze_order_execution`** — each matched job now carries `durationMs`,
    `gapSincePreviousJobMs` (retry cadence), a structured `fault` (headline error, stable
    `normalizeError` signature — the same dedupe key as `build_faulted_job_issue` — and parsed
    exception type) for non-SUCCESS jobs, and `logDigest` in place of the raw `logs` array.
  - **`get_job`** gains `includeLogDigest` — returns the same structured `fault` + digest so a
    job found by Key alone (no orderUid) can be diagnosed without the heavy order-correlated
    path; `durationMs` is always returned.
  - **`list_jobs`** returns `endTime` + `durationMs` per job.
- The digest is deliberately concise; the tool descriptions and a `note` inside every digest
  direct the agent to **`get_job_logs`** (with `minLevel`/`contains`/`onlyFailures`/`tail`)
  when the full raw logs are needed.

## [1.13.0] - 2026-07-09

### Added

- **`build_mcp_issue` tool + `send-mcp-feedback` prompt** — turn a user's report about this
  MCP server itself (a bug or general feedback: idea, friction, docs gap) into a GitHub
  issue payload (`repo`/`title`/`body`/`labels` + a prefilled new-issue `url`). BUILD ONLY —
  posting stays with the host's GitHub tooling, or the user opens the prefilled URL.
  Independent of `feedback.enabled`, which only gates the automatic nudge on failures.
- **Config self-setup guide** — new `copilot://reference/config-guide` resource (config
  template with placeholders, field docs, verification steps), and the server's initialize
  instructions now probe the config at startup: an unconfigured server announces the
  self-setup path (read guide → write config → verify with `doctor`) instead of letting
  every tool fail cryptically. The config is re-read on the next call — no restart needed.
- **`get_job_logs` filters** — all opt-in; the default call still returns the full
  (capped 500) log set, oldest first:
  - `minLevel` (`warn` | `error`) and `contains` (substring on Message) are pushed into the
    OData `$filter`, so the 500-row window is spent on matching rows.
  - `onlyFailures` — semantic failure filter: keeps logs at error/fatal level OR whose
    message mentions failure indicators (exception, failed, timeout, "unable to", denied, …),
    catching failures worded at Info level.
  - `tail: N` — last N matching logs; fetches newest-first so it reaches the end of a
    >500-row job, still returned oldest first.
  - Results now include `returned`, `totalMatching`, and `truncated`, so a capped response
    is never mistaken for the whole log.

## [1.4.0] - 2026-06-23

### Added

- **`get_order` tool** — read-only; fetch a single order's normalized detail (status,
  submission status, patient, insurance + memberId, order type, facility, place of service,
  requiredAuthorization, appointment date, ICD/CPT codes, note presence) by uid in a chosen env.
- **`doctor` tool** — read-only; probe the server's connections to its external APIs (Copilot
  BE login for prod + pre-prod, one cheap authenticated UiPath Orchestrator call per env/folder)
  and report what is reachable. For setup/onboarding debugging.
- **`sync_settings` tool (stub)** — registered placeholder for the write-side of
  `diff_settings` (push selected sections prod → pre-prod, pre-prod only, dry-run first). Not
  implemented yet; calling it returns a not-implemented error.

## [1.3.1] - 2026-06-23

### Fixed

- Publishing no longer aborts on the `prepare` lifecycle script. `bun publish` runs
  `prepare` without `node_modules/.bin` on `PATH`, so `lefthook install` exited 127 and
  failed the Publish workflow (the package never reached GitHub Packages). `prepare` is now
  `lefthook install || true`, so a missing `lefthook` no-ops during publish while local dev
  installs still wire up the git hook.

## [1.3.0] - 2026-06-23

### Added

- **`diff_settings` tool** — log into an account's prod and pre-prod tenants and return a
  normalized diff of its settings across 18 sections (file manager, outbound order
  settings/types, locations/groups/regions/fax info, clinic payers, document
  routing/reviewing rules, auto-finish rules, eligibility visibility, rendering providers,
  and — crawled from each outbound order type's specialities — specialties + referred
  providers/facilities). Optional `emr` adds the account's `emrDetailsSettings`.
  - Env-specific noise (UIDs, timestamps, dummy emails, CDN hosts) is stripped, and list
    sections are matched on a semantic key (e.g. `name`) rather than UID, so only real
    drift surfaces. Rules without a stable cross-env key are compared as content sets.
  - Scope a run with `groups` (top-level, e.g. `['orders']`) and/or `sections` (exact keys);
    the two combine as AND. Unchanged sections are omitted unless `includeUnchanged: true`.
- **`list_setting_sections` tool** — read-only, no-network companion that lists the section
  keys, labels, top-level groups, kind, and `derived` flag, so callers can discover what to
  pass to `diff_settings`' `groups`/`sections` params. Optional `group`/`emr` filters.

### Changed

- Every tool now declares MCP annotation hints (`readOnlyHint`, `destructiveHint`,
  `idempotentHint`, `openWorldHint`) so hosts can surface whether a tool mutates state.
  All tools are read-only except `clone_order` and `delete_preprod_order`;
  `list_setting_sections` is the only tool that touches no external service.

## [1.2.0]

Baseline: order clone (prod → pre-prod), clone-candidate/stuck-order scans, UiPath
queue-item build, queue browse/pull, Orchestrator job listing/logs/execution analysis,
and bundled reference resources.

[1.4.0]: https://github.com/belal-elsabbagh-apex/copilot-mcp/compare/v1.3.1...v1.4.0
[1.3.1]: https://github.com/belal-elsabbagh-apex/copilot-mcp/compare/v1.3.0...v1.3.1
[1.3.0]: https://github.com/belal-elsabbagh-apex/copilot-mcp/compare/v1.2.0...v1.3.0
[1.2.0]: https://github.com/belal-elsabbagh-apex/copilot-mcp/releases/tag/v1.2.0
