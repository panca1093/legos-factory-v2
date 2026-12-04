# Legos workspace — architecture

Status: draft, 2026-12-04. Implements `SPEC.md`. Decisions: ADR-W01…W08 in `docs/foundation/ADR.md`. Parts marked *proposed* are designed here and decided in the stage that builds them (`PLAN.md`).

## 1. Process model

```
Legos.app (one process, single owner)
├── Wails v3 shell ─ native window, WKWebView
│     └── Vue app (frontend/, embedded with -tags embedstatic)
├── Go backend (in process; backend/internal/app.Build)
│     ├── HTTP + SSE on 127.0.0.1:<random port>, per-launch token
│     ├── mailbox ─ router ─ agent runner ─ tool gate
│     ├── memory engine (+ ONNX Runtime, loaded on demand)
│     └── store: SQLite (modernc.org/sqlite)
└── child processes: agent CLIs over ACP (claude-agent-acp, codex-acp, opencode acp, agy acp)
```

- The backend starts first, then the window loads the embedded UI from the local server (W01). This is the shape measured in the Wails spike (`backend/cmd/wailsapp`).
- The UI talks to the backend over the existing HTTP API and SSE. Wails bindings are used only for native things: folder picker, screenshot, notifications, opening Finder or Terminal.
- *Proposed:* the local server binds to `127.0.0.1` on a random port and requires a token generated at launch and handed to the webview, so other local processes cannot drive the agents.
- Quitting the window stops the scheduler, drains the mailbox to a safe point, closes ACP sessions and the database.

## 2. Packages

Existing packages are kept where they fit. New ones are small and live under `backend/internal/`.

| Package | Status | Role |
|---|---|---|
| `app` | keep | config and wiring; gains the desktop defaults (data dir, auth mode `dev`, random port) |
| `http` | keep | API, SSE bus, embedded static files |
| `store` | keep | SQLite and migrations |
| `scheduler` | keep | background jobs: reflection, model unload, retries |
| `agent` | keep | ACP client and harness adapters; gains harness detection |
| `integration` | keep | GitHub and other SCM clients for the SDLC procedure and output cards |
| `usecase` | keep, shrink | business rules; role-based flows move behind the SDLC procedure |
| `model` | change | `AgentRole` stops being the identity of an agent; new Agent, Space, Thread, Delivery, Approval |
| `mailbox` | new | messages, deliveries, lanes, receipts, guards, origin and trust (W04) |
| `router` | new | picks one agent per user message; records the reason |
| `gate` | new | tool classification, turn taint, held approvals (W05) |
| `memory` | new | the MemoryOS rewrite: scopes, facts, blocks, pages, insights, graph, quarantine, recall, reflection (W06) |
| `kb` | retire | its hash embedder and RRF ideas move into `memory`; repository knowledge was already removed |
| `sandbox`, `mcpfake` | keep for tests | |

## 3. A message, end to end

1. **Composer → API.** `POST /threads/{id}/messages` with text and attachment ids. Attachments are stored first (existing chat-files path, 18 MB per message).
2. **Enqueue (one transaction).** The mailbox writes the message, one delivery and an idempotency receipt. Origin `user`, trust `trusted`.
3. **Route.** For a user message without an @mention or picked agent, the router runs: sticky check, then the classifier over each agent's soul, skills and MCP list. The chosen agent and the reason go on the delivery.
4. **Run.** The agent runner takes the delivery from the agent's lane, opens or resumes the agent's ACP session for this thread with `cwd` = the space path, the agent's soul as system prompt, and the agent's memory recall prepended. ACP events stream to the SSE bus as thinking, tool steps, reply text and usage.
5. **Gate each tool call.** The gate classifies the call (read / write / outside-read / outside-write / memory-write / ask_agent). An outside-read taints the turn. A change in a tainted turn, or a change the permission level does not allow, becomes a held approval: the turn ends, the delivery moves to the human lane, the UI shows the card and the thread flag.
6. **Approve.** The decision is stored; the approved action continues as a new delivery to the same agent, carrying the original trust.
7. **ask_agent.** A tool call becomes a typed `Question` delivery to the other agent (hop + 1, lowest trust of its causes). Its `Finding` or `Result` comes back as a delivery to the caller; both turns render in the same thread with a join line.
8. **Finish.** The turn's outputs (diff stats from git, PR from the SCM client, artifacts) become output parts of the message. Facts are recorded (F06).

Crash and restart: deliveries without a result are reconciled by id. A delivery whose `acted` bit is set (any write-class tool ran) is not retried; it is shown as interrupted with Retry.

## 4. Data

- One SQLite file in the data directory. New tables for agents, spaces, threads, messages and parts, deliveries, approvals, memory items and vectors.
- Vectors are float32 blobs scored in Go; no SQLite extension (pure-Go driver).
- Attachments live under each space's folder (layout below).
- **Data directory: `~/.legos-factory`** (owner's decision, 2026-12-04), with a new layout inside (accepted 2026-12-04):

```
~/.legos-factory/
├── factory.db              ← one SQLite store (renamed legos.db at cutover)
├── secret.key              ← unchanged; encrypts API keys in the database
├── api-keys/<harness>/<id>/ ← private CLI config home per API-key account
├── agents/<agent-id>/      ← per-agent state: session handles, soul history, memory exports
├── skills/<skill-id>/      ← installed skills (SKILL.md folders)
├── spaces/<space-id>/      ← per-space app data
│   ├── attachments/        ← was chat-files/
│   └── worktrees/          ← was worktrees/ (SDLC procedure runs)
└── legacy/                 ← knowledge/, chat/, stacks/, agent-probe/ moved here at cutover
```

  Outside the data directory, things that belong to the app, not the owner:
  - logs: `~/Library/Logs/Legos/` (readable in Console.app)
  - ONNX models: `~/Library/Caches/Legos/models/` (downloaded again when missing)
  - skill source checkouts (git, marketplaces): `~/Library/Caches/Legos/sources/`

  At cutover, API-key accounts move from `accounts/` to `api-keys/`; extra-login homes and `logs/` go to `legacy/`.

  Until cutover the web app on `main` uses the same `factory.db`, so workspace migrations only add tables and columns, and files move only in the stage 7 migration.

## 5. Harnesses

- Detection: `exec.LookPath` for each known CLI, then the CLI's own status command for the login state, cached and refreshed on window focus.
- Every agent runs through ACP (F03) on the CLI's existing session (`~/.claude`, `~/.codex`, …) or on an API-key account; Legos adds no extra CLI logins (W09). Model lists come from the harness.
- One ACP session per (agent, thread), resumed while the thread is open; idle sessions are closed after a timeout.

## 6. Routing

- Inputs: the message, the thread's active agent, and per agent: name, soul, skills, MCP list, greeting rank.
- Steps: explicit agent (mention or picker) → sticky with bonus → classifier returning one id from a fixed list → greeting order for small talk.
- The classifier is a small model call on the cheapest signed-in harness (*open:* which one, and the fallback).

## 7. Hardening

- Tool classes are a table in the gate, keyed by harness tool name and MCP server; MCP servers are outside by default.
- Taint is per turn and never clears inside it; trust is per delivery and inherited as the minimum of its causes.
- Every approval stores the action, the taint sources with author, and the decision; the audit is these rows plus delivery facts.

## 8. Memory

- Scopes: one per agent, one personal. Agents use memory tools exposed by the factory (an in-process MCP server per session, *proposed*), never the database directly.
- Recall: BM25 + embedding (multilingual-e5-small) fused, then reranked (bge-reranker-v2-m3 int8) when enabled.
- Models run through hugot's ONNX Runtime backend (CGO, `libonnxruntime.dylib` bundled in the app). Downloaded on first use, loaded on demand, unloaded after idle. Spike: embed 32 sentences 136 ms, rerank 20 pairs 585 ms, about 1.6 GB RSS with both loaded.
- Reflection runs on the scheduler, per agent, over finished threads; personal-scope results go to review.

## 9. Frontend

- Vue app in `frontend/`, restyled on the Legos design system (`docs/design-system/`): tokens, `bundle.css` classes (`lg-*`), and the desktop shell classes.
- New views: start screen, thread with AgentReply parts, agent setup, Tasks placeholder, Factory settings. Existing editor, diff and review views stay reachable from output cards.
- The web layout (top pill nav, project hub) is replaced by the sidebar shell.

## 10. Build and release

- `go build -tags embedstatic` with CGO (Wails and ONNX Runtime both need it). Full Xcode is installed on the owner's Mac.
- A `make desktop` target builds the `.app`; GitHub Releases carry unsigned builds (W01).
- Tests: Go unit and integration tests as today; mock harness for flows; a visible-window smoke check before each release (the screen must be unlocked; a locked screen suspends WebKit).

## 11. Branches

`master` is the trunk for the workspace (W08). Stage work lands on `master` through PRs from stage branches; docs may go to `master` directly. `main` keeps the web app and takes hotfixes only. At cutover, `master` becomes the default branch.
