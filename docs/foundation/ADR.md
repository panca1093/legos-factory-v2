# legos-factory foundation — architecture decisions

Status: accepted in brainstorm, 2026-10-26. Supersedes the runtime direction in
`docs/opencode-in-container-design.md` where they conflict. Evidence for many decisions
is in `docs/agent-runtime-lessons.md` (cited as "lesson #N").

Reference system: [OrchestratorInc/agent-orchestrator](https://github.com/OrchestratorInc/agent-orchestrator)
("AO", originally ComposioHQ's open-source `ao`, Go daemon, Apache-2.0). We borrow its
ideas, not its code.

**2026-12-04:** the product became a human ↔ agent workspace (`docs/workspace/POSITION.md`). ADR-W01…W08 at the end of this file record that; F01 and F02 are superseded, and F05, F08–F11 apply only inside the SDLC procedure.

## ADR-F01: Factory-first lean rebuild, not a fork and not a chat agent

> Superseded by ADR-W02 (2026-12-04).

**Decision:** rebuild the foundation around a concrete SDLC line (work order → spec → plan
→ build → inspect → verify → PR). Use AO's model (session = agent + worktree + runtime;
durable facts, derived status) as reference. Do not fork AO and do not build an
interactive chat agent.

**Why:** the SDLC line is the product; AO and Hermes cover runtime and chat, not the
line. AO is ~29 MB of Go oriented to a desktop app; bending it into a self-hosted
factory fights its design.

**Consequence:** we own the runtime pieces we need (sessions, worktrees, harness
adapters) and keep them small.

## ADR-F02: Roles map to profiles; model choice is the user's

> Superseded by ADR-W03 (2026-12-04).

**Decision:**
- *Role* = prompt + tool policy (deny by default, lesson #3) + context pack.
- *Profile* = harness + credential + model + price table.
- Each role is bound to a profile chosen by the user.

Intended defaults:

| Role | Job | Default model |
|---|---|---|
| Foreman | drives the flow, judges gates | Opus |
| Architect | spec and plan | Sonnet |
| Builder | implements tasks | GLM / Kimi K3.1 |
| Inspector | finds defects in other agents' work | Sonnet (must differ from Builder's model) |
| Cataloger | builds context packs | cheap: MiniMax / Haiku |

**Why:** a capable harness makes most models adequate, but cost and quality per role
differ. Inspector on a different model than Builder avoids shared blind spots.

## ADR-F03: One harness protocol (ACP); an agent is a command

**Decision:** every agent runs as an ACP subprocess (stdio JSON-RPC), driven by the existing Go client (`backend/internal/agent/acp.go`). An agent is configured as a command:

| Agent | Command |
|---|---|
| Claude Code | `claude-agent-acp` (Claude Agent SDK; supports session load/resume) |
| OpenCode | `opencode acp` |
| Codex | `codex-acp` |

No translation proxy or router: models without an Anthropic-compatible endpoint (GPT, OpenCode Go/Zen) run through OpenCode or Codex, not through Claude Code. A `(agent, credential, model)` combination may serve the Builder role only after passing a smoke test (edit a file, run a test, commit).

**Why:** one adapter, one event parser and one test suite against captured real streams (lesson #5). The ACP client already works. Provider tool-use quality still differs, so the smoke test decides; a router adds a failure point and lossy translation.

**To verify (PLAN M0):** permission deny via Claude Code settings (an ACP rejection cancels the turn, lesson #3); how the model is set at session creation; credential env (`ANTHROPIC_BASE_URL`, `CLAUDE_CODE_OAUTH_TOKEN`) reaches the SDK; `session/load` from the workspace volume in a new container.

## ADR-F04: Credentials are API keys or subscription tokens; models derive from them

> Narrowed by ADR-W09 (2026-12-04): no extra logins; the CLI's own session or an API key.

**Decision:**
- A credential is either an API key or a subscription token obtained by the
  harness's own login (`claude setup-token`, `codex login`,
  `opencode auth login --method device`). Stored encrypted, injected per run.
- The selectable model list is derived from the credential: a subscription shows
  only its plan's models (as OpenCode does for OpenCode Go). The agent list is
  then filtered to those compatible with the credential.
- Concurrency is limited per credential, not only per sandbox.
- Subscription credentials are allowed only in single-owner mode (ADR-F12).

**Why:** lesson #4 (same model name under two providers, silent "Workspace default"),
lesson #6 (Anthropic disallows offering claude.ai login in third-party products; a
single owner using their own token is a grey area, accepted for self-hosting only).

## ADR-F05: Foreman is an agent loop confined by a Go workflow state machine

**Decision:** the Foreman (Opus) runs as an agent loop whose only tools are workflow
transitions (`approve_spec`, `approve_plan`, `dispatch_build`, `request_inspection`,
`retry_task`, `escalate_to_human`, …). Each call is checked by a guard against the
current state; rejected calls return a tool error. Accepted decisions are stored as
facts. On restart the engine replays facts and never re-asks the Foreman for a
decision already made. The Foreman never spawns processes; the engine does, within
turn, budget and concurrency limits.

**Why:** keeps agent-loop flexibility while flow, resume and audit stay deterministic
(Temporal's workflow/activity split; slaude's "enforcement lives in gateway, never
model").

## ADR-F06: Store facts, derive status

**Decision:** persist only facts (agent activity, transitions, Foreman decisions,
task commits, PR, check and comment facts). Display status (`building`, `ci_failed`,
`awaiting_human`, …) is computed at read time.

**Why:** AO's observe → update → derive model; avoids status columns updated from
many places.

## ADR-F07: Workspace is a volume, sandbox is a container

**Decision:**
- One work order = one workspace volume (clone, worktrees, harness session state)
  living from start until PR + CI green.
- A sandbox is an ephemeral container mounting that volume while agents work.
  It dies when the PR is pushed. A CI failure re-queues the work order and a new
  sandbox resumes the owning builder's session from the volume.
- At most 3 builders per sandbox, one git worktree each (lesson #1).
- At most 3 sandboxes run at once. The rest wait in the queue. A slot belongs to a
  running container, not to a work order.

**Why:** waiting 10–30 min for CI must not hold a slot. Session state on the volume
makes resume real rather than a restart.

## ADR-F08: Verification tiers; integration environments live outside the factory

**Decision:**
1. Builder: targeted `go test` on touched packages, no `-race`, inside its own loop.
2. Work-order verify (1 per work order, in its sandbox): the repository's CI-equivalent
   checks (for loan-platform: `make vet-X test-X`, race on). The Inspector reads the
   results.
3. Integration and E2E run against an environment the project already has (local dev
   env, UAT, a compose stack). The factory provides only the **environment setup
   path**: a per-project setup command, endpoints and secrets injected into the
   sandbox. The factory does not host shared Kafka, ES or databases.

**Why:** loan-platform's CI gates only on vet and race unit tests; its
`docker-compose.integration.yml` (39 containers, about 4 GB) and DEV/UAT already exist.
Every serious project has its own env; duplicating it inside the factory is waste.

## ADR-F09: Autonomy levels: global cap L3, reduced by the diff

**Decision:** `effective_level = min(3, diff_level, inspector_level)`.
- `diff_level` is deterministic: docs-only or tests-only changes, or code whose Go AST
  is unchanged after ignoring comments and formatting, may reach L3. Any other code
  change is L2 at most. Protected paths declared per repository (migrations, money
  calculations, state transitions) always require a human.
- `inspector_level` can only lower the level, never raise it.
- L3 also requires CI green. The level applies to company repositories too.

**Why:** "does not change logic" must be provable, not an LLM opinion, in loan and
billing domains.

## ADR-F10: Failures are classed facts with owners

| Class | Example | Decides |
|---|---|---|
| provider | 5xx, insufficient funds | engine: transient → backoff retry; permanent → fail once (lesson #2) |
| infra | sandbox OOM or crash | engine: new sandbox from the volume, resume from last fact |
| task | no changes, Inspector rejects > K times | Foreman: change model, split task, escalate |
| integration | merge conflict between task branches | Foreman: re-dispatch on top of the other task, or serialize |
| verify | tests fail | engine maps failing files to the owning task → its builder; unmapped → Foreman |
| foreman | M consecutive rejected transitions | escalate to human |

Task commits are checkpoints, so steps are idempotent. Terminal failures reach a human
with Retry and Follow-up actions (lesson #8).

## ADR-F11: Scope ends at PR + CI green; the work order tracks through merge

**Decision:** the factory's job ends when the PR is open and CI is green. The work
order keeps tracking PR facts through merge or close (rebase when main moves). Review
comments are resolved by a separate follow-up work order on the PR branch.

**Why:** sandbox capacity is limited; comment resolution is a different, interactive
loop.

## ADR-F12: Single owner, self-hosted on a VM or locally

**Decision:** one owner per deployment, on a VM or a laptop. Multi-user is out of scope.

**Why:** makes subscription credentials acceptable and keeps auth simple.

## ADR-F13: Walking skeleton first

**Decision:** the first milestone is one work order, one builder, no parallelism, no
Cataloger, reaching a real PR with CI green.

**Why:** two earlier runs of the current factory never reached a PR. End-to-end proof
comes before parallelism and policy.

---

# Workspace decisions (2026-12-04)

Context: `docs/workspace/POSITION.md`. Product: `docs/workspace/SPEC.md`. Design: `docs/workspace/ARCHITECTURE.md`.

## ADR-W01: A desktop app built with Wails v3

**Decision:** Legos ships as a macOS desktop app. Wails v3 runs the Go backend in the same process and shows the Vue UI in the system webview (WKWebView). Releases are unsigned builds on GitHub Releases. No browser version, no hosted server.

**Why:** measured against Electron with the same app on 2026-12-04: `.app` 36 MB vs 283 MB, idle RSS 192 MB vs 412 MB, startup about 1 s for both; Monaco, diff and chat streaming work in a visible WKWebView window. Native UI without a webview would mean rewriting the whole frontend.

**Consequence:** CGO builds with Xcode; a visible-window check before releases (a locked screen suspends WebKit).

## ADR-W02: Conversation first; the factory is a procedure

**Decision:** the centre of the product is a thread in a space between the owner and their agents, about any subject. The SDLC work-order line is one procedure an agent can start from a thread; a work order is the record of one run.

**Why:** the owner's work is wider than software changes (inspection, data patching, review, finance, content). Supersedes F01.

## ADR-W03: Agents are a soul, a harness and a permission level

**Decision:**
- An agent persists across conversations and is defined by a soul (goal-driven text), a harness (CLI, account, model) and a permission level (full access, accept edits, ask approval), plus optional MCP servers and skills.
- Agents are not tied to folders; they work in the space they are called into.
- There are no modes or hats; every agent can do everything.
- The crew roles become templates. Onboarding creates one all-round agent.

**Why:** fixed roles made the agents lifeless and the per-role accounts and playbooks hard to manage. Supersedes F02.

## ADR-W04: One mailbox for every cause of work, with SQLite as the truth

**Decision:** user messages, agent-to-agent questions, approvals and later schedules and gateways all become typed messages and deliveries in a durable mailbox. Enqueue is one transaction (message, deliveries, receipt). Guards (hop limit 4, no task back to the sender) and an origin trust label live in the mailbox, not the prompt. Retry only before the agent acted; reconcile by delivery id after a crash.

**Why:** OpenBot's design, with its in-memory state and hand-written rollback replaced by the database, and with typed messages to stop the handoff leaks seen in the factory. Extends F06.

## ADR-W05: Outside content cannot cause a change without the owner

**Decision:** every delivery carries an origin; a turn that starts from, or reads, outside content is tainted; in a tainted turn every change becomes a held approval whatever the agent's level. Approvals appear only in the thread (card, thread flag, agent status). Memory writes from tainted turns are quarantined. All of it is enforced in the tool gate and mailbox.

**Why:** agents read PRs, tickets and web pages written by others; prompt rules alone do not stop instruction injection.

## ADR-W06: Memory lives in the factory database, with local multilingual models

**Decision:** the MemoryOS concept is rewritten inside the backend, all features in v1, on the factory's SQLite database (vectors as blobs scored in Go). Two scopes: per agent and personal. Semantic recall uses multilingual-e5-small and bge-reranker-v2-m3 (int8) through hugot's ONNX Runtime backend, loaded on demand and unloaded when idle.

**Why:** spike 2026-12-04: recall top-3 on a mixed Indonesian/English set went from 4/8 (BM25) to 8/8 (e5 + rerank); ONNX Runtime embeds 32 sentences in 136 ms and reranks 20 pairs in 585 ms; the pure-Go backend reranks in 11.4 s, too slow. No hosted embedding API is needed.

**Consequence:** about 1.6 GB RSS while both models are loaded; a 22.5 MB runtime library bundled in the app.

## ADR-W07: The factory routes; one agent answers

**Decision:** each user message is answered by exactly one agent, chosen by an explicit mention or pick, else by stickiness to the thread's active agent, else by a cheap classifier over the agents' souls, skills and MCP servers. There is no default agent; small talk uses a greeting order. Agents call each other with `ask_agent` through the mailbox.

**Why:** the owner should not have to choose whom to talk to, and a lead persona that delegates adds a hop and a single point of failure.

## ADR-W08: `master` is the workspace trunk

**Decision:** the workspace is built on a long-lived `master` branch cut from `main` on 2026-12-04. Stage work lands on `master` through PRs; docs may be committed to it directly. `main` keeps the web app and takes hotfixes only. At cutover `master` becomes the default branch.

**Why:** the workspace replaces the web app's shape (desktop, new model); a separate trunk keeps the web app shippable meanwhile.

## ADR-W09: Legos uses the CLI's existing session or an API key; no extra logins

**Decision:** an agent runs its harness on the session the owner already has in that CLI (`~/.claude`, `~/.codex`, …), or on an API-key account. Legos adds no extra CLI logins (no second subscription session per harness). A signed-out CLI shows its own login command. API keys stay: stored encrypted in the database, each with a private CLI config home under `api-keys/`. Narrows F04.

**Why:** one person, one machine, one session per CLI; extra logins added setup and state without a need. API keys are kept for providers and models a subscription does not cover (owner, 2026-12-04).

**Consequence:** the extra-login account code is removed in the cutover stage; API-key accounts move from `accounts/` to `api-keys/`. Logs and model files live under `~/Library`, not in the data directory.
