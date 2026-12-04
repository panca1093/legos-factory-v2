---
title: Stage 0 desktop shell
type: technical
author: Saifullah Panca
date: 2026-12-04
status: draft
origin: ../../foundation/ADR.md#adr-w01-a-desktop-app-built-with-wails-v3
reviewers: []
---

# Stage spec — 0 · Desktop shell

## 1. Context & Background

Stage 0 delivers ADR-W01 and the desktop tasks in the workspace plan. Stage 5 has landed through [#124](https://github.com/panca1093/legos-factory-v2/pull/124) and [#123](https://github.com/panca1093/legos-factory-v2/pull/123). The desktop launcher must preserve that MCP hub's separate authentication and give it the port actually bound at launch. The Wails spike established that Monaco, diffs, and streaming work in a visible WKWebView. Its launcher lived in scratch and needs a new entrypoint.

## 2. Goals & Non-Goals

- Launch an unsigned macOS `.app` through `make desktop`. The app runs one in-process Factory backend and loads the embedded Vue UI in a Wails v3 window.
- Protect the UI, JSON API, and SSE with a per-launch credential. Preserve the Stage 5 hub's per-session bearer tokens.
- Verify the existing sidebar and six Factory settings pages in the native window, using live app state where available.
- Keep data cutover, schema changes for new features, extra-login removal, signing, notarization, and non-macOS packaging outside Stage 0.

## 3. High-Level Architecture

```mermaid
flowchart LR
    A[Wails launcher] --> L[Loopback listener]
    A --> W[WKWebView]
    W -->|Assets, JSON, SSE| L
    H[ACP harness] -->|MCP session bearer| L
    L --> E[Echo]
    E --> D[Factory services and SQLite]
```

The desktop process owns the listener and its services. The WebView uses one origin for HTML, assets, JSON, and SSE. Reserve Wails bindings for native capabilities that need them.

## 4. Detailed Design

**Startup and shutdown.** Add `backend/cmd/legos`. Bind a listener to `127.0.0.1:0`, then set `cfg.Addr` to the listener's address and `cfg.FrontendOrigin` to its HTTP origin before `app.Build`. Use desktop dev auth with the existing local identity. Call `App.Start`, start Echo on the same listener, and wait for readiness before opening the window. The listener stays open across configuration and startup. `app.Build` uses that bound address for `Chat.HubURL` at `/api/v1/hub/mcp`. On application quit, cancel the shared context, stop accepting requests, drain HTTP within a deadline, stop the scheduler and workers, then close SQLite. Release the listener if startup fails.

**WebView bootstrap.** Generate a cryptographically random one-time launch token. Open the WebView on the bootstrap URL and exchange the token for a fresh, host-only, session-scoped cookie with `HttpOnly`, `SameSite=Strict`, and `Path=/`. Scope the cookie name and value to this launch. Consume the token atomically, respond with `Cache-Control: no-store` and `Referrer-Policy: no-referrer`, and redirect to the clean app URL. The same-origin cookie covers navigation, assets, fetch, and EventSource. Existing Factory identity and role checks still run. The desktop launch guard is enabled only by the desktop entrypoint.

```yaml
openapi: 3.0.3
info:
  title: Desktop WebView bootstrap
  version: "0.1"
paths:
  /__legos/launch:
    get:
      parameters:
        - in: query
          name: launch
          required: true
          schema:
            type: string
      responses:
        "303":
          description: Launch token exchanged once for a desktop session cookie.
          headers:
            Location:
              schema:
                type: string
                example: /
            Set-Cookie:
              schema:
                type: string
        "401":
          description: Launch token is missing, invalid, or already used.
```

**Window and packaging.** Load the bound Echo origin through the Wails window URL. Build Vue with the lockfile, copy the production bundle to the existing Echo embed directory, and compile the desktop entrypoint with CGO, Xcode, and the repo's `embedstatic` tag. The desktop-only Go module pins Wails v3.0.0. `make desktop` assembles the unsigned bundle at `tmp/desktop/Legos.app` using the Wails macOS bundle layout. Verify the app opens with the Vite server stopped. Use the existing design-system shell with a title bar, Search, Tasks (Soon), Agents, Spaces, and the Factory footer. Factory must open Agents, Harnesses and accounts, MCP servers, Skills, Memory, and Permissions. Back to app returns to the workspace.

## 5. Alternatives Considered

- A fixed port would simplify URLs, but would require handling conflicts with the web server and other desktop launches.
- Serving the bundle through Wails while keeping the API on Echo would introduce a second origin and separate handling for streaming and credentials.
- Electron was evaluated in the spike. ADR-W01 records the choice of Wails for the smaller app and lower idle memory observed on the owner's Mac.

## 6. Rollout & Migration Plan

Use `~/.legos-factory` as the packaged desktop default and honor `FACTORY_DATA_DIR` for explicit overrides. Keep `factory.db`, `secret.key`, existing app state, and installed skills in the data directory. Write app logs under `~/Library/Logs/Legos/`. Keep model downloads and skill checkouts in `~/Library/Caches/Legos/models/` and `~/Library/Caches/Legos/sources/`. Architecture §4 defines the cutover layout, including `api-keys/<harness>/<id>/`, agents, skills, spaces, and legacy folders. Preserve existing account paths until Stage 7 moves them. Existing CLI sessions and API-key accounts stay supported under ADR-W09.

1. Start with an explicit temporary `FACTORY_DATA_DIR` and a temporary home in automated tests. Verify that launching and quitting leaves a sentinel in the other store untouched.
2. Open the first packaged app in a visible window on an unlocked Mac, using the temporary store. Verify sidebar navigation, all six Factory pages, Monaco, a known diff, and incremental SSE from a fixture chat. Record results before using the owner's store.
3. Repeat with a fresh build from a clean checkout and verify quit and relaunch. The web launcher remains the rollback path. Stage 0 introduces no data moves.

## 7. Observability

Log startup phase, bound address, build version, readiness, and shutdown outcome. Record auth failures by route and reason without logging credential values, headers, or query strings. Log MCP authentication separately from desktop launch authentication. The smoke record includes the app build, whether editor rendering and diffs worked, whether SSE arrived in multiple events, and whether quit released the listener.

## 8. Security & Privacy

- Match the desktop request `Host` to the bound loopback address and port. Restrict browser API requests to the bound origin and keep the WebView on that origin. Route external navigations to the system browser without forwarding desktop credentials.
- Require the launch session for UI, assets, JSON, and SSE, with the one-time bootstrap and exact `POST /api/v1/hub/mcp` as the two special cases. The hub remains behind loopback host validation and must reject requests without a valid per-session bearer, including requests carrying only the launch cookie.
- Test missing, incorrect, replayed, and previous-launch credentials. Confirm a valid ACP bearer works without a desktop cookie, the actual hub URL uses the bound port, launch URLs disappear on redirect, and credentials stay out of logs.

## 9. Risks & Open Questions

- **WKWebView behavior.** Confirm that the pinned Wails version opens the loopback URL, preserves the bootstrap cookie on redirect, and streams SSE in a packaged app. Test off-origin navigation blocking in the same run.
- **Visible validation.** A locked screen can suspend WebKit. Run the smoke check with the screen unlocked. The spike saw a clipboard warning from synthetic Monaco clicks, so use a native click to confirm any clipboard failure.
- **Shared owner store.** Running the web and desktop launchers together can reconcile active work in the same database. Use a separate store for all verification and stop the web launcher before the first run against the owner store.
- **MCP OAuth.** The existing authorization callback expects the initiating browser's Factory session. A provider that requires sign-in in the system browser needs a desktop callback handoff. Keep the callback behind desktop authentication pending that work.

## 10. Effort & Milestones

| Milestone | Evidence |
|---|---|
| Launcher and window | Temporary-store build opens a native window and quits cleanly |
| Launch and hub authentication | Loopback integration tests cover bootstrap, API and SSE denial, and bearer-authenticated MCP on the actual port |
| Packaging and workspace smoke | Clean-checkout `make desktop` produces an unsigned app and the unlocked-window checklist passes |

Local verification on 2026-12-04 used a disposable home, Git repository, and mock agent. All six Factory pages rendered. Monaco opened a TypeScript file and showed the on-disk change against the unsaved buffer. A mock chat finished in the native window, and the loopback integration test observed multiple SSE deltas. Relaunch used a fresh port and the native quit hook released the listener cleanly. The smoke run used macOS 27.2 on arm64.

## 11. References

- [ADR-W01 · Wails desktop app](../../foundation/ADR.md#adr-w01-a-desktop-app-built-with-wails-v3)
- [ADR-W09 · CLI sessions and API keys](../../foundation/ADR.md#adr-w09-legos-uses-the-clis-existing-session-or-an-api-key-no-extra-logins)
- [Stage 0 in the workspace plan](../PLAN.md#stage-0--desktop-shell)
- [Workspace architecture and data layout](../ARCHITECTURE.md#4-data)
- [Stage 5 MCP hub contract](s5-mcp-skills.md)
- [Wails v3 window options](https://v3.wails.io/features/windows/options/)
- [Wails v3 macOS prerequisites](https://v3.wails.io/quick-start/installation/)
- [Wails v3 macOS packaging](https://v3.wails.io/guides/build/macos/)
