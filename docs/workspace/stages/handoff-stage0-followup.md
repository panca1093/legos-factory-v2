# Legos desktop handoff

**2026-12-04 WIB · `codex/stage0-desktop` · base `8b64350`**

The branch contains uncommitted Stage 0 implementation and follow-up UI changes. [Installed Legos.app](/Users/Panca/Applications/Legos.app) contains the earlier one-line Spaces and Used-strip update. It still opens the selected provider's usage details below the list. Rebuild and reinstall before testing the newer changes.

## Delivered and verified

- Stage 5 merged into `master` in order, [backend PR #124](https://github.com/panca1093/legos-factory-v2/pull/124) then [frontend PR #123](https://github.com/panca1093/legos-factory-v2/pull/123). The desktop branch starts from both merges.
- The Wails launcher serves Vue and Echo in one process on a random loopback port. WebView bootstrap exchanges a one-time launch token for a cookie. The MCP hub uses the actual bound port and its own bearer token. [Stage 0 contract and smoke notes](s0-desktop.md)
- The packaged app passed a native macOS smoke test with a temporary home and store, including Factory settings, Monaco, file diff, mock streaming chat, and clean quit and relaunch. The earlier sidebar update passed browser checks and 537 frontend tests before installation.

## Follow-up patch waiting for a new bundle

| Area | Current working-tree change | Verify next |
|---|---|---|
| Usage panel | Provider details now open in a separate panel alongside the list. Narrow windows show the details in the list's position with a Back control. | Check the panel positions in the native window and verify focus when opening, going back, and pressing Escape. |
| Antigravity | The account status probe now reads `agy usage --json`. It retains per-model-group 5h and weekly limits and converts the remaining fraction to percent used. The UI shows Gemini and Claude/GPT groups when the CLI returns them. | Refresh an already signed-in account. Compare the displayed periods and reset times with the CLI. An unavailable quota should show a dash. |
| Chats per repo | A new chat button is available on each real Space row and the project rail. It opens `/start?space=<project-id>`. The composer retains that project when it creates the thread. | Use two projects. Start from the second, send a message, and confirm the request and resulting thread both use the second project's ID. |
| Harness settings | The duplicate detected-CLI list was removed from Harnesses and accounts. The remaining list keeps CLI status, account and API-key controls, and existing role assignments. | Check that an API-key account is still manageable and each harness appears once. |
| Connections | MCP servers has its own page. Code-hosting and work-tool connections, plus Review identity, appear under **Git and work tools**. Review identity still selects who posts PR reviews. Legacy review and MCP callback URLs route to the appropriate pages. | Open both pages and exercise the legacy settings links. Keep review credentials and MCP settings intact. |

The latest full frontend run passed **538 tests**, and the focused Go tests passed for Antigravity quota parsing and account status. The subsequent lint check found an unused `Button` import in `frontend/src/features/workspace/SettingsPage.vue`. This is the first build blocker to clear. That lint run stopped before typecheck, and the follow-up patch has no native smoke run or installation yet.

## Chat work still open

- **Composer sizing.** The reported issue is the Start screen's short input area and crowded toolbar. Increase the comfortable writing area while keeping controls usable in a narrow window. Review `StartView.vue`, `ChatComposer.vue`, and `chats.css`. The current patch changes project selection only.
- **Interrupt.** There is no user-facing Stop control or chat stop route. `Chat.Send` deliberately detaches the backend turn from the stream request, so closing the stream does not stop the run. Harness cancellation primitives already exist. Wire a stop action to the active, authorized turn, preserve partial text, and verify that both the provider run and any waiting approval settle. Verify with a blocked fake harness, then through the UI. [Chat use case](../../../backend/internal/usecase/chat.go)
- **Prototype fidelity.** The desktop shell reuses the Vue frontend. The workspace spec records the new prototype's intended desktop layout and flows. The linked artifact could not be opened in the review environment, so visual parity against the prototype remains unchecked. Use the actual prototype or exported frames for a side-by-side pass before making broader layout changes. [Workspace spec](../SPEC.md)

## Resume and verify

1. Preserve the local branch changes. Remove the unused import, then run frontend lint, typecheck, and tests. Run focused Go tests for the changed account and chat behavior.
2. Verify Usage, per-repo chat, Harnesses, and Git/MCP settings with fixtures first. Keep desktop runs on a temporary `HOME` and explicit `FACTORY_DATA_DIR` to protect the owner's store.
3. Run `make desktop` on macOS to produce `tmp/desktop/Legos.app`. Open the new bundle with the test profile. Replace the personal install only after the smoke test and retain a backup of the previous executable.

MCP OAuth in the system browser still needs the desktop callback handoff documented in the Stage 0 contract.
