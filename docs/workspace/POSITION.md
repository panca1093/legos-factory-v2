# Position: legos as a human ↔ agent workspace

Status: draft, from the 2026-12-04 brainstorm. Nothing here is built. It is the yardstick for the next designs and for which old ADRs still hold.

## Why

Legos so far is a software factory: a work order goes through a state machine and roles (Foreman, Architect, Builder, Inspector, Cataloger) run as short-lived prompts. The agents have no identity; only the factory persists.

What the owner wants now is wider. A conversation can be about anything: inspecting code, finding a validation, patching data, reviewing a PR, but also finance or content. It may end in an action or not. The person should not have to pick who to talk to. The software factory stays, because development work still needs it, but it is no longer the whole product.

## The model

```
Workspace (legos)
├── Room          = a folder or repository the user already has
│   └── threads   ← conversations in that folder
├── Agents        = persistent characters, each with a desk
│   └── Desk      ← config the user sets inside the factory
└── Factory       = the platform
    ├── Accounts / harnesses   ← the user's own logged-in CLIs
    ├── MCP connections        ← allowed per agent
    ├── Skills catalog         ← installable per agent
    ├── Memory                 ← MemoryOS concept, factory is the gatekeeper
    ├── Mailbox + router       ← every cause of work goes through it
    └── Procedures             ← the SDLC state machine is one of them
```

## Decisions

### Rooms
- A chat always opens from a folder or repository the user already has. The existing Add project flow is the entry point.
- There is no built-in "home" room, and agents do not create rooms.
- A room holds many threads, as the chat rail does today. Chat keeps working as it does now.

### Agents and desks
- An agent is a character with a soul and a desk. It persists across conversations.
- Every agent can do everything. There are no modes or hats (no Librarian/Builder split as a system rule).
- The user sets up each desk inside the factory:

| Desk field | Used for |
|---|---|
| Soul | persona and tone |
| Scope (short text, e.g. "Go backend, data patching") | main input for the router |
| Folders / repos: mounted, or borrowable | the router; what the agent may work in |
| Harness + account + model | picked from the detected CLIs |
| MCP connections allowed | permission, and a router signal |
| Skills from the catalog | permission, and a router signal |
| Permission level | full access / accept edits / ask approval |

- Onboarding creates **one** all-round agent. It answers everything.
- The current crew (Foreman, Architect, Builder, Inspector, Cataloger) become **templates** for adding an agent: a ready soul, scope and permission level the user then edits.
- The technical roles `chat` and `pr_reviewer` (`backend/internal/model/agent.go`) disappear as roles: any agent chats, and PR review is work a desk can be set up for.

### Permission levels
- **Full access**: acts without asking.
- **Accept edits**: file edits in the room or desk go through; anything else that changes the world (push, PR, writing MCP calls, shell outside the allowlist) asks.
- **Ask approval**: every change asks.
- An approval is a delivery held in the human's lane of the mailbox. The agent's turn ends; the approved work continues as a new delivery.
- Content written by someone other than the user can never trigger an action without approval, whatever the desk's level. See [Hardening: outside content](#hardening-outside-content).

### Hardening: outside content

Confirmed 2026-12-04. Goal: text that someone other than the user wrote cannot make an agent change anything without the user's approval, even on a full-access desk.

**What counts as outside content**
- someone else's PR diff, review comments and description
- pages fetched from the web
- tickets, emails, chat messages pulled in through MCP or a gateway
- results of MCP tools that read data from outside the machine
- files in third-party repositories, and in any folder the user did not add as a room
- gateway messages from senders not on the allowlist

The user's own chat messages, files in the user's own rooms and desks, and the factory's own records are trusted.

**Rules (enforced in code, not in the prompt)**
1. **Origin on every delivery.** The mailbox stamps each delivery with its origin: `user`, `agent`, `schedule`, `gateway:<sender>`, `external`. A delivery from another agent inherits the lowest trust of the deliveries that caused it, so tainted work cannot be laundered through a teammate.
2. **Taint per turn.** A turn becomes tainted when it starts from untrusted origin, or when any tool result in it is outside content. Tool classes are tagged once in the factory: a web fetch, a read-type MCP tool on an outside service, reading a path outside rooms and desks are taint sources. Taint never clears inside the turn.
3. **Tainted turn → every change asks.** From the first tainted step on, any action that changes something (file write, shell outside the read-only allowlist, push, PR, writing MCP tool, `ask_agent` with an action request, memory write) becomes a held approval, whatever the desk level. Read and search stay free, so the agent can still investigate.
4. **The approval shows why.** The approval card names the outside source that tainted the turn and the exact action, so the user decides with the evidence in view.
5. **Memory writes from tainted turns are quarantined** and never reach the personal scope without review (same rule as Memory below).
6. **Gateways are untrusted by default.** Only senders on the allowlist count as `user`; everything else is `gateway:<sender>`.
7. **Audit.** Each turn records its origin, its taint sources and every approval decision.

**Not covered:** a user who approves a harmful action shown on the card. The card makes that visible; it does not prevent it.

### Routing
The factory always answers through exactly one agent. There is no default agent. With one agent, routing is trivial. With more, the factory decides from the desk configs:

1. **@mention** → that agent.
2. **Sticky**: the thread's active agent keeps the message while the topic continues. The step 4 classifier also runs here, with a bonus for the active agent, so it only switches when another desk clearly fits better.
3. **Room folder** belongs to exactly one desk → that agent.
4. **Cheap LLM classifier** reads each desk's scope, skills and MCP and returns one agent id from a fixed list.

Greetings and small talk use a static priority order.

Mid-conversation, the active agent can call `ask_agent(agent, question)`. The factory delivers it through the mailbox. The answer can land in the room or in a side thread; both are allowed.

### Mailbox
One durable front door for every cause of work: the user, another agent, a schedule, a gateway. It follows OpenBot's design (`MyBook/wiki/learnings/ai-agents/openbot-architecture.md`, `openbot-implementation.md` §8): message vs delivery, lanes, retry only before the agent acted, crash reconcile by delivery id.

Improvements over OpenBot proposed in the brainstorm (not yet decided one by one):
- SQLite is the truth: enqueue = message + deliveries + idempotency receipt in one transaction. No in-memory state with hand-written rollback.
- Typed messages (`Handoff`, `Finding`, `Question`, `Approval`, `Result`) with required fields, so a lost handoff becomes an error instead of a silent leak.
- Guards in the mailbox, not in the prompt: hop limit, no task back to the sender, token budget per thread.
- An origin trust label on every delivery.
- The `acted` bit per tool class: read-only calls do not count as acting, so more failures can retry or fail over.

### Memory
- Two scopes only: **per agent** and **personal** (per user). There is no room memory: what a room knows is its own files and thread history.
- The MemoryOS concept (`Project/memoryos`) is **rewritten inside the factory**, not taken as a dependency, and **all of it is in v1**: scoped facts with reconciliation (add / replace / repeat), history (a replaced fact is closed, not deleted), single-valued predicates, expiring facts, self-edited blocks, knowledge pages with review, insights that go stale when a cited fact changes, the entity graph, quarantine of low-trust content, one-call saving with `related` facts, secret redaction, reranked recall, and background reflection.
- Storage follows the factory database. Today that is **SQLite only** (`modernc.org/sqlite`, pure Go, no Postgres in the backend). If Postgres is ever added, vectors go to pgvector there.
- On SQLite, vectors are stored as blobs and scored in Go, like `internal/kb` does now. `sqlite-vec` is a C extension and cannot be loaded into pure-Go `modernc` (to verify before design).
- Agents write through MemoryOS tools; the factory owns the server, the scopes and the trust rules:
  - an agent cannot write to another agent's scope
  - writes to the personal scope are quarantined first
  - content from an untrusted origin never passes

### Harness connection
Must feel like Orca or herdr: no configuration. Scan PATH for `claude`, `codex`, `opencode`, `agy`, check each CLI's own login, and offer "Use" with one click; the model list comes from the CLI. No API-key form unless the user wants one. The four ACP adapters that exist today already use the local login.

### The software factory
The work-order state machine stays, as a **procedure** an agent can start when work needs a reviewable, replayable change (plan → build → inspect → PR). Ordinary conversation never goes through it.

The work order changes approach: it is no longer the front door. It becomes the record of one run of the SDLC procedure, started from a conversation.

### What the old setup becomes
- **Per-role accounts** → the account, harness and model on each agent's desk.
- **Role playbooks** → skills from the catalog, installed per agent.
- **Roles** → templates for new agents (see Agents and desks).

## Effect on the foundation ADRs (`docs/foundation/ADR.md`)

| ADR | Effect |
|---|---|
| F01 Factory-first, not a chat agent | **Reversed.** Conversation is the centre; the factory is a procedure |
| F02 Roles map to profiles | **Replaced** by agents with desks; roles become templates |
| F03 One harness protocol (ACP) | Holds |
| F04 Credentials: API keys or subscription tokens | Holds; subscription login via the CLI is the default path |
| F05 Foreman loop confined by a state machine | Holds **inside the SDLC procedure only** |
| F06 Store facts, derive status | Holds, and extends to the mailbox |
| F07 Workspace volume, sandbox container | Already superseded by the local worktree model |
| F08–F11 Verification, autonomy, failures, scope ends at PR | Hold **inside the SDLC procedure only** |
| F12 Single owner, self-hosted | Holds |
| F13 Walking skeleton first | Holds as a method |

## Open questions

1. **Router model:** which account and model run the step 4 classifier, and what happens when no account is cheap?
2. **Same room vs side thread:** who decides per call, the calling agent or a fixed rule?
3. **Mailbox limits:** hop limit and per-thread budget values; whether each improvement above is in v1.
4. **Local ONNX models from Go (spike first):** decided to run multilingual models locally, as MemoryOS does: `multilingual-e5-small` for embeddings and `bge-reranker-v2-m3` (int8 ONNX) for reranking, both downloaded on first use and pinned to a revision. To prove in a spike: the Go ONNX runtime needs CGO and the `onnxruntime` shared library (the backend is pure Go today), the XLM-R tokenizer in Go, model sizes on disk, and recall quality on Indonesian + English. Jev (TypeSafe) is not an option: the factory only uses its `/v1/systemone` judgment endpoint, and no embedding or rerank endpoint is known.
5. **Migration:** how existing work orders, per-role accounts and playbooks move into the new shape (data, not direction: the direction is decided above).
6. **Naming:** "Factory" now names the platform; does the product, the nav and the SDLC procedure need new names?
7. **Gateways** (Discord first, from the earlier roadmap): when, and their default trust level.
