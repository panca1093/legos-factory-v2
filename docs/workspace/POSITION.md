# Position: legos as a human ↔ agent workspace

Status: accepted, 2026-12-04 brainstorm and design review. Nothing here is built yet. The product spec is `SPEC.md`, the system design `ARCHITECTURE.md`, the build order `PLAN.md` (all in this folder). Architecture decisions are ADR-W01…W08 in `docs/foundation/ADR.md`.

## Why

Legos so far is a software factory: a work order goes through a state machine and roles (Foreman, Architect, Builder, Inspector, Cataloger) run as short-lived prompts. The agents have no identity; only the factory persists.

What the owner wants now is wider. A conversation can be about anything: inspecting code, finding a validation, patching data, reviewing a PR, but also finance or content. It may end in an action or not. The person should not have to pick who to talk to. The software factory stays, because development work still needs it, but it is no longer the whole product.

## Platform

A **desktop application**, not a web app (ADR-W01). Wails v3 wraps the Go backend and the Vue frontend in a native webview, one process per machine, single owner. Unsigned builds through GitHub Releases. No browser tab, no hosted server.

Measured on 2026-12-04 against Electron with the same app: `.app` 36 MB vs 283 MB, idle RSS 192 MB vs 412 MB, startup about 1 s for both. In a visible window, the Monaco editor and chat streaming work in both. Monaco diff failed in both because of an app CSS bug, fixed in PR #120.

## The model

```
Workspace (legos)
├── Agents        = persistent characters: soul + harness + permission level
├── Spaces        = folders or repositories the user already has
│   └── threads   ← conversations in that folder
├── Tasks         = (under construction) work that outlives one thread
└── Factory       = the platform, shown as settings
    ├── Harnesses                ← the user's own logged-in CLIs, used as they are
    ├── MCP servers              ← outside services, allowed per agent
    ├── Skills                   ← installable per agent
    ├── Memory                   ← per agent + personal, factory is the gatekeeper
    ├── Permissions              ← defaults and the outside-content rule
    ├── Mailbox + router         ← every cause of work goes through it (not a screen)
    └── Procedures               ← the SDLC state machine is one of them
```

## Decisions

### Spaces
- A space is a folder or repository the user already has. "Room" was the brainstorm word; the product says **space**.
- There is one way in: the start screen. Its space picker lists recent folders, then "Add folder as space…" and "Clone a repository…". New thread and new space are the same action.
- There is no built-in home space, and agents do not create spaces.
- A space holds many threads, as the chat rail does today.

### Agents
- An agent is a character that persists across conversations: a **soul**, a **harness** (CLI, account, model) and a **permission level**. Optional: MCP servers and skills it may use.
- **Agents are not tied to a folder.** No mounting or borrowing: an agent works in whichever space it is called into.
- Every agent can do everything. There are no modes or hats.
- Onboarding creates **one** all-round agent. Adding another agent uses the same form as the first, started from a template.
- The crew (Foreman, Architect, Builder, Inspector, Cataloger) become **templates**: a ready soul and permission level the user edits.
- **Souls are goal-driven by default.** The factory default and every template state: the goal (a result that can be checked), how the agent works (restate the request as a check, read before changing, smallest change that fully solves it, loop until the check passes, show the evidence), when to ask the owner, and what never to do.
- The technical roles `chat` and `pr_reviewer` (`backend/internal/model/agent.go`) disappear as roles.

### Permission levels
- **Full access**: acts without asking.
- **Accept edits**: file edits in the space go through; anything else that changes the world (push, PR, writing MCP calls, shell outside the allowlist) asks.
- **Ask approval**: every change asks.
- An approval is a delivery held in the human's lane of the mailbox. It shows **only in the thread**: a card where the agent stopped, an amber flag on the thread row in the sidebar, and the agent's status "Waiting for you". There is no approvals page.
- Content written by someone other than the user can never trigger an action without approval, whatever the level. See below.

### Hardening: outside content

Goal: text that someone other than the user wrote cannot make an agent change anything without the user's approval, even at full access.

**What counts as outside content**
- someone else's PR diff, review comments and description
- pages fetched from the web, and links attached in the composer
- tickets, emails, chat messages pulled in through MCP or a gateway
- results of MCP tools that read data from outside the machine
- files in third-party repositories, and in any folder the user did not add as a space
- gateway messages from senders not on the allowlist

The user's own messages and attachments, files in the user's own spaces, and the factory's own records are trusted.

**Rules (enforced in code, not in the prompt)**
1. **Origin on every delivery.** The mailbox stamps each delivery with its origin: `user`, `agent`, `schedule`, `gateway:<sender>`, `external`. A delivery from another agent inherits the lowest trust of the deliveries that caused it.
2. **Taint per turn.** A turn becomes tainted when it starts from an untrusted origin, or when any tool result in it is outside content. Tool classes are tagged once in the factory. Taint never clears inside the turn.
3. **Tainted turn → every change asks.** From the first tainted step on, any change (file write, shell outside the read-only allowlist, push, PR, writing MCP tool, `ask_agent` with an action request, memory write) becomes a held approval, whatever the level. Read and search stay free.
4. **The approval shows why**: the outside source and its author, and the exact action.
5. **Memory writes from tainted turns are quarantined.**
6. **Gateways are untrusted by default.**
7. **Audit.** Each turn records its origin, its taint sources and every approval decision.

**Not covered:** a user who approves a harmful action shown on the card.

### Routing
The factory always answers through exactly one agent. There is no default agent. With one agent, routing is trivial. With more:

1. **@mention** or the agent picker in the composer → that agent.
2. **Sticky**: the thread's active agent keeps the message while the topic continues; the classifier runs with a bonus for the active agent.
3. **Cheap LLM classifier** reads each agent's soul, skills and MCP servers and returns one agent id from a fixed list.

Greetings and small talk use a static priority order (Factory › Agents › Greeting order). The thread header names who answers and why ("matches 'Go backend' in Kai's soul").

Mid-conversation, the active agent can call `ask_agent(agent, question)`. The factory delivers it through the mailbox; the answer lands in the same thread with a join line.

### Mailbox
One durable front door for every cause of work: the user, another agent, a schedule, a gateway. It follows OpenBot's design (message vs delivery, lanes, retry only before the agent acted, crash reconcile by delivery id), improved:
- SQLite is the truth: enqueue = message + deliveries + idempotency receipt in one transaction.
- Typed messages (`Question`, `Handoff`, `Finding`, `Approval`, `Result`) with required fields.
- Guards in the mailbox, not in the prompt: hop limit 4, no task back to the sender; token use per thread recorded, not enforced, in v1.
- An origin trust label on every delivery.
- The `acted` bit per tool class: read-only calls do not count as acting.

### Memory
- Two scopes only: **per agent** and **personal**. There is no space memory: a space knows its files and its threads.
- The MemoryOS concept is **rewritten inside the factory**, all of it in v1 (scoped facts with reconciliation, history, single-valued predicates, expiry, blocks, pages with review, insights, entity graph, quarantine, one-call saving, secret redaction, reranked recall, reflection).
- Storage is the factory's SQLite database (`modernc.org/sqlite`); vectors as blobs scored in Go. SQLite is the factory's own store, never an MCP server.
- Semantic recall uses local multilingual ONNX models (multilingual-e5-small, bge-reranker-v2-m3 int8) through hugot's ONNX Runtime backend, loaded on demand and unloaded when idle (ADR-W06).
- Agents write through memory tools; the factory owns scopes and trust: no writes to another agent's scope, personal writes are reviewed first, untrusted content never passes.

### Harness connection
No configuration: scan PATH for `claude`, `codex`, `opencode`, `agy`, check each CLI's own login, offer "Use" with one click; models come from the CLI. There are no extra CLI logins: Legos uses the session each CLI already has. API-key accounts stay, under Factory › Harnesses (W09).

### Tasks
A sidebar entry, **under construction**. It will hold work that outlives one thread: scheduled runs, work across spaces, SDLC procedure runs. Until it exists, everything starts from a thread.

### The software factory
The work-order state machine stays as a **procedure** an agent can start when work needs a reviewable, replayable change (plan → build → inspect → PR), shipped as the `sdlc-procedure` skill. Ordinary conversation never goes through it. A work order is the record of one procedure run.

### What the old setup becomes
- **Per-role accounts, extra CLI logins** → gone; each agent picks a harness and model, and the harness runs on the CLI's existing session or on an API-key account (W09).
- **Role playbooks** → skills, installed per agent.
- **Roles** → templates.
- **Approvals page, Factory dashboard** → approval cards in threads, Factory settings.

## Effect on the foundation ADRs (`docs/foundation/ADR.md`)

| ADR | Effect |
|---|---|
| F01 Factory-first, not a chat agent | **Superseded by W02.** Conversation is the centre; the factory is a procedure |
| F02 Roles map to profiles | **Superseded by W03.** Agents with soul, harness and permission; roles become templates |
| F03 One harness protocol (ACP) | Holds |
| F04 Credentials: API keys or subscription tokens | **Narrowed by W09.** The CLI's existing session, or an API key; no extra logins |
| F05 Foreman loop confined by a state machine | Holds **inside the SDLC procedure only** |
| F06 Store facts, derive status | Holds, and extends to the mailbox |
| F07 Workspace volume, sandbox container | Already superseded by the local worktree model |
| F08–F11 Verification, autonomy, failures, scope ends at PR | Hold **inside the SDLC procedure only** |
| F12 Single owner, self-hosted | Holds; the desktop app is the deployment |
| F13 Walking skeleton first | Holds as a method |

## Open questions

1. **Router model:** which account and model run the classifier, and what happens when no account is cheap?
2. **Data directory:** `~/.legos-factory` is kept; its new layout is proposed in `ARCHITECTURE.md` §4.
3. **Migration:** how existing work orders and playbooks move into the new shape; extra CLI logins are dropped, API-key accounts kept.
4. **Naming:** "Factory" names the platform settings; does the SDLC procedure need its own name?
5. **Gateways** (Discord first): when, and their default trust level.
6. **ONNX leftovers:** hugot's pure-Go XLM-R tokenizer is inexact (drift unmeasured); a quantised e5 is untried.
