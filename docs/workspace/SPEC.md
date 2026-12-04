# Legos workspace — specification

Status: draft, 2026-12-04. Why and the decisions: `POSITION.md`. How it is built: `ARCHITECTURE.md`. Order of work: `PLAN.md`. Decisions cited as W01…W08 (`docs/foundation/ADR.md`).

Visual reference:
- Prototype canvas "Legos desktop shell": https://claude.ai/artifact/FcdfoT9eGdgNABRmJUMHbM. Its "Full flow" artboard plays every screen below.
- Design system "Legos": https://claude.ai/artifact/TJ6NAv2RfBuY53bnUoMDQD. The cards DesktopShell, HeldApproval, AgentReply, Composer and SettingsPage are the components named below.
- A copy of the design system's README, tokens and CSS is in `docs/design-system/`.

## 1. Goal

A desktop app where one person talks to their own agents about anything, inside folders they already have. The app routes each message to the right agent, lets agents call each other, keeps each agent's memory, and asks the person before anything risky. Software work can run through the SDLC procedure when it needs a reviewable change.

**Done for the workspace v1:** the ten-step flow in §4 works against real harnesses on the owner's Mac, with the outside-content rule enforced in code.

## 2. Non-goals (v1)

- Multi-user, teams, shared accounts (F12).
- A hosted or browser version.
- Tasks (scheduled and cross-space work): the entry exists, the feature does not.
- Gateways (Discord, email).
- Space-level memory.
- Signing and notarising the macOS app.

## 3. Entities

| Entity | Key fields | Notes |
|---|---|---|
| Agent | id, name, avatar colour, soul (text), template?, harness, account, model, permission level, mcp_allow[], skills[], greeting rank | not tied to a folder (W03) |
| Template | name, default soul, default permission level, suggested skills | Foreman, Architect, Builder, Inspector, Cataloger, Blank |
| Space | id, path, kind (git / folder), display name, last opened | a folder the user already has |
| Thread | id, space, title, active agent, created, updated | many per space |
| Message | id, thread, author (user / agent), parts[] | see §6 |
| Delivery | id, message, to agent or human lane, origin, trust, hop, state, acted, receipt | the mailbox unit (W04) |
| Approval | delivery id, agent, exact action, taint sources[], decision, decided_at | a held delivery in the human lane |
| Harness | cli, version, login state, models[] | detected, not configured |
| MCP server | name, command or URL, outside (bool), tools[] with class | outside services only; SQLite is never one |
| Skill | name, folder, SKILL.md | installed per agent |
| Memory item | scope (agent id / personal), kind (fact / block / page / insight), trust, quarantined | W06 |
| Work order | thread, procedure run facts | record of one SDLC procedure run |

## 4. User flow

The prototype's ten steps. Each is a requirement.

1. **Connect an agent.** First launch shows the CLIs found on PATH (`claude`, `codex`, `opencode`, `agy`) with their login state. A signed-in CLI has "Use"; a CLI that is not signed in offers "Sign in in Terminal"; a missing one offers "How to install". No extra logins: a CLI is used with the session it already has. "Use an API key instead" is a link to Factory › Harnesses.
2. **Meet your first agent.** Name (default "Kai"), the factory default soul (editable, with "Reset to default"), the harness and model just chosen, the permission level (default Accept edits). "Create Kai".
3. **Start.** The start screen: greeting, the composer, and under it the space picker. With no space yet the picker is open: recent folders, "Add folder as space… ⌘O", "Clone a repository…". With a git space, "Continue uncommitted work · N files" appears. Starter questions sit below. The same screen opens for "+" next to Spaces and for ⌘N.
4. **First answer.** The thread header names the agent and why ("your only agent"). The reply follows §6. The sidebar shows the agent as working with a live dot on the thread.
5. **Add an agent: template.** "+" next to Agents opens the template picker (five crew templates and Blank).
6. **Add an agent: setup.** The same form as step 2: name, goal-driven template soul, harness and model, permission level; MCP servers and skills under "Advanced". No folder field.
7. **Routed, joined, approval in the thread.** With two agents, the router picks one and the header says why. The agent may call another with `ask_agent`; a join line marks it. When a change is held, a HeldApproval card sits in the thread; the thread row in the sidebar carries an amber flag; the agent's status reads "Waiting for you". Approve or Deny in the card. After approval the agent continues as a new delivery.
8. **Tasks.** Sidebar entry with a "soon" tag; its page says it is under construction and offers "Start a thread".
9. **Factory settings.** ⌘, or the sidebar foot. A settings screen (§8).
10. **Search everything.** ⌘K or the sidebar search: threads, agents and actions (add an agent, add folder as space, start the SDLC procedure in this thread).

## 5. Window and navigation (DesktopShell)

- Title bar 52 px: OS window controls (84 px reserved), sidebar toggle, breadcrumb space / thread, agent panel toggle. No search in the title bar.
- Sidebar 256 px, in order: Search (⌘K), Tasks, Agents (with "+"), Spaces (with "+"; the open space lists its threads), and at the foot Factory (⌘,) and plan usage.
- Agent row: avatar in the agent's colour, name, one-line status, state dot (working = info, done = success, idle = line-strong, waiting for you = warning).
- Thread row: title, live dot while an agent works, amber approval flag with count while something waits.
- Agent panel (328 px, optional, pushes the thread): the agents in this thread with soul summary, harness, MCP, skills, permission; the thread's mailbox deliveries with origin labels.

## 6. Messages

**User message:** text plus attachments (images, files, files from the space, links). Links are fetched as outside content.

**Agent turn (AgentReply), four parts, each left out when empty:**
1. **Thinking**, collapsed: "Thought for Ns".
2. **Work log**, collapsed when done, open while working: a summary that counts what happened ("Read PR #121, ran 1 command, edited 2 files") with the diff size, expanding to tool steps (name, argument, duration, state).
3. **Reply**, plain text, streamed with a caret.
4. **Outputs**, one card per artefact: code changes (branch, files, +/−, pushed or not), pull request, artifact, file. A card opens the thing.

**Join line:** "Inspector joined · Kai asked for a review".

**HeldApproval card:** the exact action ("Push 2 commits to fix/outbox-tx"), the agent and its permission level; when tainted, the source and its author ("a review comment by @ext-contrib on PR #121"); buttons "Approve and <verb>", "Show the diff", "Deny". After a decision the card stays, resolved, without buttons.

## 7. Composer

- Attachment chips above the text, each removable.
- "+" menu: Add files or photos (up to 18 MB a message), Take a screenshot, Add a file from this space, Add a link.
- Agent picker: Auto (more than one agent) or the agent's name; picking an agent is the same as an @mention.
- Model and effort of the picked agent; permission level of the picked agent; dictation; send (Enter).

## 8. Factory settings (SettingsPage)

"Back to app", "Search settings ⌘F", grouped nav, rows of title + one-line description + one control.

| Group | Page | Rows |
|---|---|---|
| Agents | Agents | each agent (Edit); templates (Browse); greeting order |
| Agents | Harnesses | each detected CLI with its login state, the login command when signed out, and which agents use it; API-key accounts ("Add an API key") |
| Connections | MCP servers | each server, marked outside, with the agents allowed; "Connect a server" (lists tools before any agent can use them) |
| Connections | Skills | catalog with the agents using each skill, `sdlc-procedure` among them; "Add from a folder" |
| Knowledge | Memory | per-agent and personal stores with counts; personal writes waiting for review; "Reflect in the background"; "Semantic recall" |
| Safety | Permissions | level for new agents; "Outside content always asks" (always on, not a toggle); read-only shell allowlist |

## 9. Behaviour rules

- **Routing** as in POSITION §Routing. The decision and its reason are stored with the delivery and shown in the header.
- **Hardening** as in POSITION §Hardening. Enforced in the mailbox and the tool gate, never by prompt.
- **Mailbox guards:** hop limit 4; no task back to its sender; token use per thread recorded.
- **Memory** as in POSITION §Memory. Personal writes wait for review in Factory › Memory.
- **SDLC procedure:** an agent with the `sdlc-procedure` skill can start it from a thread; the work order's progress shows in that thread as output cards; F05 and F08–F11 apply inside it.

## 10. Open questions

1. Router model and its fallback when no cheap model is available.
2. Data directory layout inside `~/.legos-factory` (proposal in `ARCHITECTURE.md` §4, awaiting the owner).
3. Migration of existing work orders and playbooks; extra CLI logins are dropped, API-key accounts are kept (W09).
4. Default souls: final text for each template (the prototype has Kai and Inspector).
5. Whether `ask_agent` may ever answer in a side thread (POSITION allows it; the prototype only shows same-thread).
