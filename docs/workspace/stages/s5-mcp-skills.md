# Stage spec: 5 — Factory as MCP hub, skills catalog with marketplaces

Status: approved to build, 2026-12-04 (owner: "kerjakan tahap 5: factory jadi MCP client untuk akses ke tempat lain dan berikan izin ke agent"; skills import "seperti plugin/marketplace Claude"). Builds on W02–W05 (`w02-w05.md`). Fixed names below are the contract between the parallel builders.

## Goal

1. **MCP hub.** The factory is the only MCP client. It holds the connections to outside MCP servers (existing `mcp_servers` records: stdio or HTTP, token or OAuth, discovered tools with `read_only`). Each agent session gets ONE MCP server, the factory's hub, showing only the tools that agent is allowed. Every hub call goes through the gate (W05), so permission, taint and held approvals are enforced by the factory for every harness that speaks MCP, not by harness callbacks.
2. **Skills catalog.** Skills use the Agent Skills format (a folder with `SKILL.md`: YAML frontmatter `name`, `description`, then instructions; optional extra files). The catalog imports skills from a local folder, from a git repository, from a **Claude-Code-style plugin marketplace** (`.claude-plugin/marketplace.json`), and from the owner's Claude Code install (`~/.claude/skills`, installed plugins). Skills are installed per agent.

## What exists (read before building)

- `usecase.MCPServers` (`usecase/mcp.go`): create/update/delete, `Discover` (tools via `agent.ListMCPTools`), OAuth, per-tool toggles (`Enabled`, `ReadOnly`), `Selection(role)`, `WorkbenchServers`. `agent.CallMCPTool` calls one tool on a server.
- Today the chat passes the servers straight to the harness (`model.MCPSelection` → ACP `mcpServers`, Claude only, `SupportsMCP`), and `gateSelection` (chat.go) narrows by persona `mcp_allow` and routes every allowed call through the permission callback.
- Playbooks: `backend/internal/kb/defaults/playbooks/<role>/*.md` (markdown with frontmatter `title`, `description`, `role`).
- Persona `mcp_allow` (entries: a server name or a full `mcp__server__tool`) and `skills` (stored, not enforced).

## Data

**`042_skills.sql`** (builder B)
- `skill_sources(id TEXT PK, kind TEXT NOT NULL, ref TEXT NOT NULL, name TEXT NOT NULL, last_synced_at INTEGER, last_error TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL)` — kind ∈ `builtin|folder|git|marketplace|claude_code`; ref = path, git URL or `owner/repo`.
- `skills(id TEXT PK, source_id TEXT NOT NULL REFERENCES skill_sources(id) ON DELETE CASCADE, name TEXT NOT NULL, description TEXT NOT NULL, plugin TEXT NOT NULL DEFAULT '', version TEXT NOT NULL DEFAULT '', path TEXT NOT NULL, sha TEXT NOT NULL, installed INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL)`; unique `(name)` among installed skills is enforced in the usecase (a second skill with the same name gets `name-2`).
- Installed skill files are copied to `<data dir>/skills/<skill-id>/` (owner data). Marketplace and git checkouts are a cache under `~/Library/Caches/Legos/sources/<source-id>/` (`os.UserCacheDir()`), re-fetchable.

**`043_mcp_hub.sql`** (builder A)
- `hub_sessions(token TEXT PK, user_id TEXT NOT NULL, persona_id TEXT NOT NULL, chat_id TEXT NOT NULL, created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL)` — tokens are random 32 bytes hex; only the SHA-256 of the token is stored (column holds the hash).

## Builder A — MCP hub (backend)

Package `backend/internal/hub` (no `http` import; HTTP handler lives in `http/hub.go`).

```go
// Session is what a hub token unlocks.
type Session struct{ UserID, PersonaID, ChatID string }
type Tool struct { Name, Description string; InputSchema json.RawMessage; ReadOnly bool } // Name is "server__tool" (server names are unique)

// Upstreams lists the servers and tools an agent may use and calls them; backed by usecase.MCPServers.
type Upstreams interface {
    Tools(ctx context.Context, s Session) ([]Tool, error)                           // enabled tools of enabled servers, narrowed by the persona's mcp_allow
    Call(ctx context.Context, s Session, name string, args json.RawMessage) (string, error)
}
// Guard is the gate for one call: it classifies, taints, decides, and for a hold asks the owner in the chat (blocking until answered or expired).
type Guard interface {
    Check(ctx context.Context, s Session, server, tool string, readOnly bool, args json.RawMessage) (allowed bool, reason string, err error)
}
// Skills is optional (nil → no skill tools). Builder B implements it.
type Skills interface {
    ForPersona(ctx context.Context, personaID string) ([]SkillInfo, error)
    Read(ctx context.Context, personaID, name string) (string, error)          // SKILL.md body
    ReadFile(ctx context.Context, personaID, name, path string) (string, error) // a file inside the skill folder, no path escape
}
type SkillInfo struct{ Name, Description string }

type Hub struct { Up Upstreams; Guard Guard; Skills Skills; Sessions *Sessions }
func (h *Hub) Handle(ctx context.Context, s Session, req json.RawMessage) (json.RawMessage, error) // one MCP JSON-RPC message: initialize, notifications/initialized, tools/list, tools/call, ping
type Sessions struct{ DB *sql.DB; Now func() time.Time }
func (x *Sessions) Issue(ctx context.Context, s Session, ttl time.Duration) (token string, err error)
func (x *Sessions) Resolve(ctx context.Context, token string) (Session, error) // ErrUnknownSession when missing or expired
func (x *Sessions) Revoke(ctx context.Context, token string) error
```

- **Skill tools** on the hub when `Skills != nil` and the persona has skills: `skills__list` (names + descriptions), `skills__read {name}`, `skills__read_file {name, path}`. They are reads of the owner's installed content: allowed, never taint.
- **Classification for hub calls:** a tool whose discovered `read_only` is true is `outside_read`; false or unknown → `gate.Classify` name rules (outside_write by default). The user's own per-tool "ask" toggle still always holds.
- **HTTP endpoint** (`http/hub.go`): `POST /api/v1/hub/mcp` (MCP Streamable HTTP, JSON responses; no SSE needed), auth by header `Authorization: Bearer <hub token>` only — not the user session cookie; registered outside the user-auth group. Rate-limit nothing. Bind stays 127.0.0.1.
- **Chat wiring** (usecase): when a persona answers and the harness accepts HTTP MCP servers (ACP `initialize` → `agentCapabilities.mcpCapabilities.http == true`; record this on the harness), the turn issues a hub token (TTL = turn timeout + 5 min, revoked at turn end) and passes exactly one MCP server to the harness: `{type: "http", name: "legos", url: "http://<listen addr>/api/v1/hub/mcp", headers: [{name: "Authorization", value: "Bearer <token>"}]}`, with Claude's `strictMcpConfig` kept so the account's own connectors stay out. The `Guard` implementation lives in usecase and reuses the turn's `turnGate`, the approval rows and the chat's `askUser` flow, so held hub calls show as the same HeldApproval card. When the harness lacks HTTP MCP, keep today's path (`gateSelection` passthrough) unchanged.
- **Tests:** JSON-RPC round trips (initialize, tools/list filtered by `mcp_allow`, tools/call allowed / held+approved / held+denied / expired), token hashing, expiry, revoke, wrong token → 401, read_only annotation beats name rules, user ask always holds, taint from an allowed outside read makes a following write hold, skills tools present only with Skills and persona skills, `skills__read_file` refuses `../`.

## Builder B — skills catalog (backend)

Package `backend/internal/skills` (pure: parse, import, copy) + `usecase/skills.go` (rules) + `http/skills.go`.

- **Parse:** `SKILL.md` frontmatter `name` (required, ≤64, `[a-z0-9-]`), `description` (required, ≤1024); body is the instructions. Reject a skill folder with symlinks pointing outside it, files over 1 MB, or more than 200 files.
- **Sources and import:**
  - `builtin`: the existing playbooks become skills on first start (one skill per playbook file; name from role + file, e.g. `inspector-security`; description from frontmatter). Installed, read-only (cannot be deleted, can be uninstalled).
  - `folder`: a local path containing one skill (has `SKILL.md`) or a `skills/` dir of skills.
  - `git`: a URL or `owner/repo` (GitHub); shallow clone with the system `git` (exec, 60 s timeout, no credential prompts: `GIT_TERMINAL_PROMPT=0`); then treated as a folder.
  - `marketplace`: a git repo with `.claude-plugin/marketplace.json` (`{name, owner, plugins: [{name, source, description, version}]}`; `source` is a relative path or a git/GitHub object). Listing a marketplace shows its plugins; installing a plugin imports every `skills/<name>/SKILL.md` under the plugin folder (also `.claude-plugin/plugin.json` `skills` paths if present). Commands, agents and hooks in a plugin are ignored and reported as skipped.
  - `claude_code`: scans `~/.claude/skills/*/SKILL.md` and `~/.claude/plugins/**/skills/*/SKILL.md` (read only; copied in on import).
- **Install model:** importing a source lists skills (not installed); installing copies files to `<data dir>/skills/<id>/` and sets `installed`. Sync re-fetches the source and updates changed skills (by content sha); an installed skill whose source dropped it stays installed and is marked `orphaned` in the view. Uninstall removes the copy; delete source removes its skills.
- **Per agent:** `persona.skills` holds skill **names**. Builder B validates names on persona create/update (unknown name → 400) — edit `usecase/personas.go` minimally for this.
- **Prompt:** when a persona answers, its installed skills are listed after the soul: `Skills you can use (read the full instructions with the skills__read tool before using one):` + `- name: description` lines. If the harness gets no hub, include each skill's `SKILL.md` body instead (cap 8 KB per skill, 32 KB total, note truncation). Builder B adds a `SkillsPrompt(ctx, persona) string` method; builder A or the integration step calls it where the soul is prepended.
- **hub.Skills implementation:** `usecase.Skills` implements `ForPersona`, `Read`, `ReadFile` (path cleaned, must stay inside the skill folder).
- **API** (`/api/v1`): `GET /skills` → `{"skills":[{id,name,description,source_id,source_kind,plugin,version,installed,orphaned,used_by:[persona names]}]}`; `POST /skills/:id/install`, `POST /skills/:id/uninstall`; `GET /skill-sources` → `{"sources":[...]}`; `POST /skill-sources` `{kind, ref}` (folder/git/marketplace/claude_code) → creates and syncs, returns `{"source":{...},"skills":[...]}` (for a marketplace: `"plugins":[{name,description,version,skills:[names],installed}]`); `POST /skill-sources/:id/sync`; `DELETE /skill-sources/:id`; `POST /skill-sources/:id/plugins/:plugin/install` (marketplace). Engineer role for writes. Errors in the existing shape.
- **Tests:** parse rules, symlink/size refusal, folder import, git import against a local bare repo fixture (no network), marketplace import against a fixture repo with two plugins, claude_code scan with a fake HOME, install/uninstall/sync/orphan, builtin playbooks seeded once, persona skill-name validation, `ReadFile` path escape refused, prompt text with and without hub, truncation.

## Builder C — frontend

- **Factory › MCP servers** (`/settings/mcp`): keep the existing server management; add per server an "Agents allowed" row (chips of personas; toggling edits that persona's `mcp_allow` via `PATCH /personas/:id`) and show each tool's read/write (from `read_only`). Copy: "Agents reach these through Legos. Every write asks according to the agent's permission level."
- **Factory › Skills** (`/settings/skills`), rows style like the other settings pages:
  - Installed skills: name, description, source, used by; Uninstall.
  - Sources: each with kind, ref, last sync, error; Sync, Remove.
  - "Add a marketplace" (input `owner/repo` or git URL) → shows plugins with descriptions and skill names → "Install plugin".
  - "Import from a folder" (existing local pick-folder flow), "Import from a git repository", "Import from Claude Code" (one click; shows what it found before installing).
  - Before installing anything from a marketplace, git or Claude Code: a confirm listing the skills and their descriptions ("Skills are instructions your agents will follow. Install only what you trust.").
- **Agent form** (`AgentForm`, Advanced): MCP chips from `GET /mcp-servers` (server names, multi-select → `mcp_allow`); Skills chips from `GET /skills` installed (→ `skills` names). Empty MCP selection = all servers (say so under the chips).
- **Command palette:** "Add a skill marketplace", "Import skills from Claude Code".
- Types and a `skills` store; unit tests for the store, the confirm-before-install, and the agent form chips.

## Integration (after A and B merge; builder D or the fix round)

- App wiring: `hub.Hub{Up: usecase adapter over MCPServers, Guard: usecase gate guard, Skills: usecase.Skills, Sessions}`; `SkillsPrompt` called next to the soul.
- A turn with a hub: `strictMcpConfig`, one `legos` server; persona `mcp_allow` enforced by `Upstreams.Tools`; held hub calls use the chat approval flow.

## Checks

- `go vet ./... && go test ./...`; `npm run build && npm run test && npm run lint`.
- Builder A's and B's test lists above.
- A persona with `mcp_allow: ["github"]` sees only github tools through the hub; a write tool call on an `ask` persona shows a HeldApproval in the thread and runs only after Approve.
- Importing a fixture marketplace and installing one plugin makes its skills appear in the agent form and in the next turn's prompt.

## Out of scope

Plugin commands, agents and hooks; publishing a marketplace; MCP for harnesses without HTTP MCP support (they keep today's path); upstream connection pooling (per-call connect is fine for now).
