# Gemini CLI as a fourth agent

Status: plan, 2026-11-20. Nothing built. Open decisions are at the bottom.

## Goal

Gemini CLI becomes a fourth agent beside Claude, Codex and OpenCode. A user can sign in with their own Google
account (subscription) or add a Gemini API key, assign it to roles with the same chips, and pick its models. Usage
shows up per account like the others.

## What Gemini CLI offers over ACP (read from upstream source, `packages/cli/src/acp/`, main, 2026-11-20)

| Area | Gemini CLI | What the factory does today | Gap |
|---|---|---|---|
| Start | `gemini --acp` (`--experimental-acp` is deprecated) | spawns `Command` from `AgentSpecs` | new spec only |
| Install | `npm install -g @google/gemini-cli` | `InstallHint` | none |
| Account isolation | `GEMINI_CLI_HOME`: `.gemini/` (settings, OAuth cache) lives under it | `accountEnv` per agent | one env var, like `CODEX_HOME` |
| Auth | `initialize` returns `authMethods`: `oauth-personal` (Google login), `gemini-api-key`, `vertex-ai`, gateway. Client may need to call `authenticate` | never calls `authenticate`; Claude and Codex are pre-logged-in | **new**: call `authenticate` with the account's method after `initialize` |
| Model list | `session/new` returns `models: {availableModels[{modelId,name}], currentModelId}` | reads `configOptions` with `category: "model"` only | **new**: read `models` as a fallback |
| Model select | `session/set_model` (unstable) | `session/set_config_option` | **new**: fallback call |
| Modes | `session/new` returns `modes`: `default`, `autoEdit`, `yolo`, plus `plan` (read-only) only when plan is enabled in settings; set with `session/set_mode` | `setMode` via config option `category: "mode"`; read-only roles fail if the mode is missing | **new**: `modes` fallback + a way to keep read-only roles read-only |
| File system | proxies reads and writes through the client when `clientCapabilities.fs` is sent | we send no `fs` capability, so it uses its own disk access | none (same as today) |
| MCP | servers in `session/new`, permission requests name the server | `SupportsMCP` is claude-only | later, not in this plan |
| Usage | the prompt result carries `usage` (input, output, total tokens) and `_meta.quota.model_usage` per model | reads `usage` from the prompt result | likely works; verify field names in the spike |
| Limits | quota per model is in `_meta`; no `status` command like `claude auth status` | Claude/Codex limit bars | show tokens only at first |

## Spike so far (gemini 0.70.0, no credentials)

- `gemini --acp` starts, and `initialize` returns authMethods `oauth-personal`, `gemini-api-key`, `vertex-ai`,
  `gateway`.
- `GEMINI_CLI_HOME=<dir>` creates `<dir>/.gemini/`, so accounts are isolated like `CODEX_HOME`.
- With no credentials, `session/new` fails with -32000 "Gemini API key is missing or not configured." The factory
  can map that error to `signed_out`.
- npm skipped the `keytar` and `node-pty` install scripts. Where the OAuth token is stored without keytar
  (file vs Keychain) is still to check.
- Still needs a credential: model list shape, `plan` mode, usage fields, and Builder writes.

## User decisions (2026-11-20)

- Install: yes (done). Roles: **all 5**, so read-only enforcement is required (decision 3 below).
- Auth v1: Google login + Gemini API key.

## Steps

1. **Spike (read-only, ~30 min).** Install the CLI and log in one scratch account under a scratch `GEMINI_CLI_HOME`.
   Then confirm by driving `gemini --acp` with a probe script:
   - whether `session/new` works without `authenticate` once OAuth is cached
   - the shape of `models`, `modes` and `usage`
   - whether `plan` mode appears and really blocks writes
   - whether `GEMINI_API_KEY` in the process env works with no login
   - the login command and a status check, e.g. whether `gemini` without a TTY has a non-interactive auth check
2. **Harness.** `acp.go`: provider `gemini` (`agentProvider`, `Name`). Add an `authenticate` step when the spec asks for
   it. Model listing and selection fall back to `models` / `session/set_model`, and mode setting falls back to
   `modes` / `session/set_mode`. Unit tests with a fake agent speaking both shapes.
3. **Registry.** In `AgentSpecs`, add `gemini` with the command, install hint, login command, status probe from the
   spike, `accountEnv` → `GEMINI_CLI_HOME=<home>`, and Roles per decision 2.
4. **API-key accounts.** Reuse #109's sealed-key path. The Gemini account kind "API key" injects `GEMINI_API_KEY`;
   there is no base URL or model map (Gemini model ids are already real).
5. **Read-only roles.** Per decision 3.
6. **UI.** The agent card appears automatically from `/agents`. Add a Gemini icon/colour and the API-key form variant
   (key only), and show a tokens-this-week line instead of limit bars, as API accounts have since the usage-split PR.
7. **Verify.** Live: a chat on Gemini answers and the footer shows the Gemini model. A Builder work order on a scratch
   repo edits and commits. A read-only role cannot write. Usage rows carry the Gemini account.

One PR, built by subagents: harness (steps 2, 5) ∥ registry + accounts + UI (steps 3, 4, 6), after the spike.

## Decisions needed

1. **Install now?** The spike needs `npm install -g @google/gemini-cli` on this machine plus one Google login in
   a scratch home. Yes or no.
2. **Roles.** Builder + Chat first, which is the safest, or all five like Codex (Codex accepted that Inspector may edit).
3. **Read-only enforcement** for Foreman, Architect and Inspector, if decision 2 includes them:
   (a) `plan` mode, enabled through a factory-written settings file per run (path to confirm in the spike).
   (b) A tool exclude list in that settings file, like OpenCode's deny list.
   (c) Don't offer those roles.
   I lean (a)+(b) together if the spike shows a per-run settings path; otherwise (c).
4. **Auth kinds** for v1: Google login (subscription) + Gemini API key. Vertex AI and the gateway come later.
