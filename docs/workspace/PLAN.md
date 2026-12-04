# Legos workspace — plan

Status: draft, 2026-12-04. Implements `SPEC.md` with `ARCHITECTURE.md`. Replaces `docs/foundation/PLAN.md` as the active plan; the foundation milestones live on inside the SDLC procedure (stage 7).

## How we work

- Trunk: `master` (W08). Each stage gets a short stage spec at `docs/workspace/stages/<n>-<name>.md`, approved by the owner before code.
- Each stage is built on its own branch and lands on `master` through a PR: Opus implements and opens the PR → Fable reviews → Opus fixes → Fable re-checks → merge. Then the next stage.
- A stage does not start until the previous stage's check passes.
- Every stage ends with a check that can be run, not a judgement.

## Stage 0 — Desktop shell

| Task | Verify |
|---|---|
| `backend/cmd/legos` Wails v3 app: backend in process, embedded UI, random port, per-launch token | The app launches; a request without the token is refused (test) |
| Data directory decided (SPEC §10 Q2) and wired as the desktop default | Launching the app never touches the other store (test with a temp HOME) |
| Sidebar shell restyled on the design system: title bar, Search, Tasks (soon), Agents, Spaces, Factory foot | Visible-window check against the prototype's step 9 screen |
| Factory settings screen with the six pages, current data where it exists | Each page renders; Back to app returns |
| `make desktop` builds an unsigned `.app` | Fresh clone → `make desktop` → app opens |

**Stage check:** a visible-window pass (screen unlocked) with the Monaco editor, the diff view and a streamed chat, as in the Wails spike.

## Stage 1 — Mailbox

| Task | Verify |
|---|---|
| Tables and the enqueue transaction (message, deliveries, receipt) | Duplicate enqueue with the same key writes once (test) |
| Lanes per agent and a human lane; the runner takes from lanes | Two messages to one agent run in order; two agents run in parallel |
| Typed messages with required fields | A `Handoff` without its fields is rejected (test) |
| Guards: hop limit 4, no task back to the sender; token use recorded | Fifth hop refused; a task back to its sender refused (tests) |
| Origin and trust on every delivery; lowest trust inherited | Table tests |
| `acted` bit per tool class; reconcile after crash | Kill-and-restart test: an unacted delivery retries, an acted one shows as interrupted |
| Existing chat goes through the mailbox | Current chat tests pass unchanged |

## Stage 2 — One agent, spaces and the thread

| Task | Verify |
|---|---|
| Agent entity (soul, harness, model, permission); factory default soul | API tests |
| Harness detection and the Connect screen (flow step 1) | Fake PATH fixtures: signed in, signed out, missing |
| Meet your first agent (flow step 2) | Creates the agent; Reset restores the default soul |
| Spaces and the start screen with the space picker (flow step 3) | Add folder, clone, recent folders; "Continue uncommitted work" appears only with git changes |
| Agent sessions: one ACP session per (agent, thread), soul as system prompt | Real `claude` run in a test space answers |
| AgentReply parts: thinking, work log, reply, outputs | Parser tests on captured ACP streams for each harness |
| Composer: attachments, "+" menu, agent picker, model, permission, dictation | UI tests; links are marked outside content |

**Stage check:** flow steps 1–4 on the owner's Mac with Claude Code.

## Stage 3 — Hardening

| Task | Verify |
|---|---|
| Tool class table per harness and MCP server | Table tests |
| Turn taint and permission levels in the gate | Tests: full access + tainted turn → write held; accept edits → push held |
| Held approvals in the human lane; card in the thread; thread flag; agent status | UI and API tests; approve continues as a new delivery |
| Audit rows for origin, taint sources and decisions | Query test |

**Stage check:** a fixture PR with an outside review comment asking for a push ends in a held approval naming the comment's author.

## Stage 4 — More agents and routing

| Task | Verify |
|---|---|
| Templates with goal-driven souls (all five + Blank) | Each template creates an agent with its soul and level |
| Add an agent: same form as the first, Advanced for MCP and skills (flow steps 5–6) | UI test |
| Router: mention and picker, sticky, classifier, greeting order; reason stored and shown | Router table tests with a scripted classifier |
| `ask_agent` with join line and typed replies | Two-agent test: question, finding, same thread |
| Agent panel: agents in the thread, mailbox deliveries | UI test |

**Stage check:** flow step 7 with Claude Code and Codex as two agents.

## Stage 5 — Skills, MCP servers and Factory settings

| Task | Verify |
|---|---|
| Skills catalog, install per agent, "Add from a folder" | An agent without a skill cannot see it (test) |
| MCP servers: connect once, list tools, allow per agent, outside by default | An agent not allowed a server gets no tools from it |
| Playbooks become skills | Existing playbooks appear in the catalog |
| ⌘K search over threads, agents and actions (flow step 10) | UI test |

## Stage 6 — Memory

| Task | Verify |
|---|---|
| Scopes, facts with reconciliation and history, predicates, expiry | Ported MemoryOS tests pass against SQLite |
| Blocks, pages with review, insights, entity graph | Tests |
| Quarantine and secret redaction; personal writes reviewed | Tainted write lands in quarantine (test) |
| Recall: BM25 + e5 + reranker via ONNX Runtime; load on demand, unload when idle | Recall set from the spike: e5 + rerank ≥ 8/8; RSS drops after idle |
| Reflection on the scheduler | A finished thread yields facts for its agent |
| Factory › Memory page | UI test |

## Stage 7 — SDLC procedure and cutover

| Task | Verify |
|---|---|
| `sdlc-procedure` skill starts a work order from a thread; progress as output cards | A thread request ends with a PR card |
| Foundation milestones (F05, F08–F11) run inside the procedure | Existing state-machine tests pass |
| Migration of existing work orders and playbooks (SPEC §10 Q3); remove extra-login code, keep API-key accounts (W09) | Import test on a copy of the owner's store |
| Cutover: `master` becomes the default branch; the web app is archived | Default branch switched; release published |

## After v1

Tasks (scheduled and cross-space work), gateways (Discord first), signing and notarisation.
