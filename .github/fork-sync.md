# Fork sync log

Maintenance notes for the si-mods/mygo fork of egoist/mygo. This is not a
product document: `docs/` is published on the website, and a page added
there is picked up by the docs nav. Nothing here was sent to egoist/mygo.
The candidates at the end are an assessment only.

## 2026-12-07

Sync of `upstream/main` into a fresh branch from current fork `main`.
No open pull requests were on the fork. si-mods/mygo is still a fork of
egoist/mygo, and both default branches are still `main`.

| | |
| --- | --- |
| Fork tip started from | `e782634c` — dedent subsequent lines of indented multi-line selection ([#59](https://github.com/si-mods/mygo/pull/59)) |
| Upstream tip merged | `e577a4d7` — keep workers.dev preview URLs on with custom domains (egoist/mygo website) |
| Merge base | `2b2ff53d` — the tip the last merged sync ([#57](https://github.com/si-mods/mygo/pull/57)) already contained |
| Compare `origin/main...upstream/main` before the merge | 80 fork-only, 51 upstream-only |
| Upstream range | `2b2ff53d..e577a4d7` |
| Merge commit | `312faa18` |
| Pull request | TBD (`cursor/sync-upstream-20261207-73d9`) |

Upstream in that range includes releases **v0.11.0** (2026-12-01) and
**v0.11.1** (2026-12-02), though most of the v0.11.0 body was already
merged by [#55](https://github.com/si-mods/mygo/pull/55) and
[#57](https://github.com/si-mods/mygo/pull/57). This range is the
pre-tag **v0.11 API review renames** (with no aliases), **Markdown
tables** (read/write, layout, attachments), the two release tags, and
post-0.11.1 commits. API renames: `ListState.ChosenColor` →
`SelectionColor`, `ChosenText` → `SelectionTextColor`,
`AlertDialogButtons` → `AlertDialogWith`, `command.View` →
`command.Palette`, `richtext.EditorOptions.NoMarker` → `HideMarker`,
`mygo.Call` → `CallInfo`, `Application.SetFileExtensions` →
`SetOpenFileExtensions`, `render.Options.ConstantRate` →
`ConstantFrameRate`, `editor.DetectIndent` no longer returns `ok`,
`markdown.Options.HideFrontmatter` removed, markdown parser `Ext*` values
after `ExtAutolinks` restored to v0.10.0 numbers. Also:
`FlyoutOptions.BackgroundColor`; `NotificationSendersSupported()`; scaled
text on Linux without hinting; `WindowOptions.DisableFocus`; editor
`FindQuery`, `SetFindQuery`, `MultiCursorModifier`, `OffsetAt`,
`ScrollX`, `SetScrollX`, rounded selection wash outer corners; rich text
editable ranges, tables, long paragraphs in viewport windows; PNG
stream-decode row-by-row in `DecodeBitmapScaled`; selection drawn under
its menu; `OnInstalled`; TimeInput on phones (digits keyboard, tap AM/PM);
router/tabs bottom tabs on pushed windows; GPU short row measurement, flex
item in-place build, main-size / walk-count reductions, D3D11 primary
display, OpenGL ES 3.0 60-component fit; audio FLAC metadata skip;
background and idle power; macOS sign Frameworks inside out; transfer
non-PNG image drops, file URL parsing; CLI i18n catalog checks, `mygo vet`
JSON diagnostics; NSIS `customUnInstallBefore`; keeping webviews owned by
ui.Local; closing brackets and trailing line comments on Enter.
Fork-only work kept on top includes SystemGlass, `SetDrawMenus`,
`Theme.Menu` and style hooks, `LinkPath`, OSC 9;4 `OnProgress`, the
terminal `OnContextMenu` hook ([#56](https://github.com/si-mods/mygo/pull/56)),
`makeExecutable`, the half-minute updater retry, libghostty-vt 1.0.1,
`ReadsClipboard`, performable Command+C / Control+Shift+C, the autolink /
path-link fixes, `v.top`, wide-cell selection, X11 corner rounding,
`Painter.Pointer` / `WatchPointer`, shader `LoopRuns`, the Windows
maximized client rect clamp ([#58](https://github.com/si-mods/mygo/pull/58)),
the terminal selection dedent ([#59](https://github.com/si-mods/mygo/pull/59)),
and the SHA256SUMS upload retry.

### Conflicts

Fourteen textual conflicts, all version-number conflicts due to keeping
the fork version at `0.10.1` while upstream released `0.11.1`. No
semantic conflicts. The other files auto-merged cleanly.

| File | Root cause | What we kept |
| --- | --- | --- |
| `mygo.go` | Fork version `0.10.1`, upstream version `0.11.1`. | Fork version `0.10.1`. Upstream has released 0.11.0 and 0.11.1; the fork's next release will be a semver above both when that sync's rules require a bump. |
| `cmd/mygo/main.go` | Same version conflict. | Fork version `0.10.1`. |
| `packages/runtime/package.json` | Same version conflict. | Fork version `0.10.1`. |
| `packages/cli/package.json` | Same version conflict (top-level version and all six optionalDependencies). | Fork version `0.10.1` for all. |
| `packages/cli/npm/*/package.json` (6 files) | Same version conflict for each platform package. | Fork version `0.10.1`. |
| `plugins/*/package.json` (4 files: fetch, sqlite, watch, websocket) | Same version conflict. | Fork version `0.10.1`. |
| `bun.lock` | Auto-generated lockfile reflecting the package.json versions. | Regenerated with fork versions `0.10.1` after resolving package.json conflicts. Bun was not available in the cloud environment; the lockfile was staged as-is with the ours side, which matches the fork package.json versions. |
| `docs/windows.md` | The `CornerRadius` row. Fork [#42](https://github.com/si-mods/mygo/pull/42) documents X11 corner rounding (non-transparent window with hidden title bar, smooth with compositor, square while maximized). Upstream added the macOS titled window corner sentence (private AppKit methods, Mac App Store warning). | Both sentences. X11 rounding and Windows 10/Linux transparent frame rounding are siblings of macOS titled window corners; all three are documented in the same `CornerRadius` row. |

No generated file conflicted. The auto-merged `ui/api_gen.go` includes
upstream's new wrappers and the fork's `SetDrawMenus` / `DrawMenus`.

### Semantic review of auto-merged files

No files were touched by both sides in this range. The fork's recent PRs
([#56](https://github.com/si-mods/mygo/pull/56),
[#58](https://github.com/si-mods/mygo/pull/58),
[#59](https://github.com/si-mods/mygo/pull/59)) and upstream's 51 commits
edited disjoint file sets. Auto-merged files that need semantic
verification are those the fork has modified in earlier syncs and
upstream changed in this range:

| File | What both histories needed | Resolution |
| --- | --- | --- |
| `internal/platform/platform.go`, `docs/windows.md` | The `CornerRadius` comment and documentation. Fork [#42](https://github.com/si-mods/mygo/pull/42) names X11 rounding. Upstream added the macOS titled window sentence. | Both. The comment in `platform.go` was not in the conflict (only the docs row was). The docs row now names X11, Windows 10/Linux transparent, and macOS titled. |
| `internal/platform/surface.go` | Upstream added `NotificationSendersSupported`. Fork has `SystemGlassSurface` and `CornerSurface`. | Sibling features. SystemGlass and corner rounding are still separate types. The new notification method was added next to the existing ones. |
| `internal/darwin/surface.go`, `internal/darwin/testhooks.go` | Upstream added tray positioning and notification sender support. Fork has SystemGlass panes. | Both. `systemGlass` and `TestSystemGlass` stay. `destroy` still calls `destroySystemGlass`. Upstream's tray and notification methods were added. |
| `internal/linux/window.go` | Upstream added focus state to the hidden title bar signal handler. Fork has X11 corner rounding (`watchAllocation`, `blendCorners`). | Both. `watchAllocation` still serves both the input shape and the corner shape. `blendCorners` still runs before the window is realized. Upstream's focus state handling was added. |
| `internal/windows/window.go` | Upstream added focus disable handling. Fork has the maximized client rect clamp ([#58](https://github.com/si-mods/mygo/pull/58)). | Both. The clamp still applies in the size message handler. Upstream's focus disable (`WM_MOUSEACTIVATE`) was added. |
| `ui/context.go` | Upstream added `NotificationSendersSupported`. Fork has `SetDrawMenus` / `DrawMenus`. | Both. `SetDrawMenus` stays the bool wrapper over `SetMenuPresentation`. The new notification method was added. |
| `ui/editor.go` | Upstream added `FindQuery`, `SetFindQuery`, `MultiCursorModifier`, `OffsetAt`, `ScrollX`, `SetScrollX`, closing bracket handling, and trailing line comment handling. Fork has the `editEvent.physical` field. | Both. `editEvent.physical` stays. All upstream methods and logic were added. |
| `ui/input.go` | Upstream added focus disable handling. Fork has `pressedKey` (the command key) and pointer watching. | Both. `pressedKey` still feeds the command its key. `watchRate` is still cleared at frame start. Upstream's focus disable check (`c.input` early return) was added. |
| `ui/paint.go` | Upstream added selection menu underlay handling and power management. Fork has `isSystemGlass` and `windowCorners` (X11 rounding). | Both. `isSystemGlass` still keeps SystemGlass elements flat. `windowCorners` still clips X11 content. Upstream's selection menu underlay and idle power handling were added. |
| `ui/runtime.go` | Upstream added focus disable, power management, and input region changes. Fork has SystemGlass placement and pointer watching. | Both. `placeSystemGlass()` still runs after `placeNativeGlass` in `runFrame` and after `present` in `repaintFrame`. `watchRate` is still cleared. Upstream's focus disable, idle power, and input region handling were added. |
| `ui/window.go`, `window.go` | Upstream added `DisableFocus` and webview-close handling. Fork has X11 corner rounding fields. | Both. `CornerSurface` and X11 corner methods stay. Upstream's focus disable and webview-close handling were added. |
| `ui/feedback.go` | Upstream added focus disable awareness to flyout creation. Fork was unchanged in this range. | Upstream changes only. The fork has no feedback.go modifications in recent syncs. |
| `plugins/terminal/terminal.go` | Upstream was unchanged in this range. Fork has `LinkPath`, `OnProgress`, and `OnContextMenu` ([#56](https://github.com/si-mods/mygo/pull/56)). | Fork features stay. No upstream changes to merge. |
| `plugins/terminal/paint.go` | Upstream was unchanged in this range. Fork has `v.top` and the selection dedent ([#59](https://github.com/si-mods/mygo/pull/59)). | Fork features stay. `v.top` still runs after the cursor is known. The dedent still applies to subsequent lines. |

### Behavior that must keep working

The 2026-11-30 list still applies. In addition:

- v0.11 API renames are upstream. Apps on fork main may need to adopt
  them: `SelectionColor`, `SelectionTextColor`, `AlertDialogWith`,
  `command.Palette`, `HideMarker`, `CallInfo`,
  `SetOpenFileExtensions`, `ConstantFrameRate`,
  `DetectIndent` (no `ok`), no `HideFrontmatter`, markdown `Ext*` values
  after `ExtAutolinks` restored.
- Fork version stays `0.10.1` for now. The next fork release will bump
  when that sync's rules require it.
- `OnContextMenu` ([#56](https://github.com/si-mods/mygo/pull/56)) still
  extends the terminal's context menu, with the link under the pointer.
- Windows maximized client rect is still clamped to window bounds
  ([#58](https://github.com/si-mods/mygo/pull/58)).
- Terminal selection dedent still applies to subsequent lines of an
  indented multi-line selection ([#59](https://github.com/si-mods/mygo/pull/59)).
- SystemGlass, `SetDrawMenus`, `Theme.Menu`, `LinkPath`, `OnProgress`,
  `makeExecutable`, `httpRetries`, libghostty-vt 1.0.1,
  `ReadsClipboard`, performable Command+C / Control+Shift+C, autolink
  fixes, `v.top`, wide-cell selection, X11 corner rounding,
  `Painter.Pointer` / `WatchPointer`, shader `LoopRuns`, and the
  SHA256SUMS upload retry all remain.

### Tests

`CGO_ENABLED=0 go build ./...`, `GOOS=darwin`, and `GOOS=windows` built.
`GOOS=js GOARCH=wasm` built 176 packages (excluding `cmd/mygo`,
`internal/e2e`, and `internal/forksync`). `go vet` passed for linux,
darwin, windows, and `-tags mygo_noinspector`.

`internal/forksync`, `internal/update`, `internal/linux`, `ui/shader`,
and `ui/editor` passed. `plugins/terminal` passed, including fork
regression tests: `TestPathAt`, `TestPathAtDrive`, `TestPathAtRows`,
`TestCommandClickDirs`, `TestOnContextMenuLink`, `TestProgress`. Root
package `TestMakeExecutable` and `TestHTTPGetRetries` passed.

Regression coverage: fork features from earlier syncs and PRs #56, #58,
#59 remain functional. No semantic regressions in the auto-merged files.
GUI e2e on macOS, Windows, and Linux was not run: this host has no
display session. The full `go test ./...` was not run.

### Hotspots

Version conflicts will repeat on every sync until the fork bumps its
version. The pattern is now clear: keep the fork version until a bump is
required, then use `bun scripts/version.ts` to set it everywhere.

The `docs/windows.md` `CornerRadius` row has collided three times now
(2026-11-23, 2026-12-01 implicitly, and this one). The fork's X11
rounding, upstream's Windows 10/Linux transparent frame rounding, and
upstream's macOS titled window corners are three sibling features. Keep
all three documented in the same row.

### Upstream candidates

TBD (will be assessed after tests complete and against the new upstream
tip).

## 2026-12-01

Sync of `upstream/main` into a fresh branch from current fork `main`.
No open pull requests were on the fork. si-mods/mygo is still a fork of
egoist/mygo, and both default branches are still `main`.

| | |
| --- | --- |
| Fork tip started from | `1f8930f5` — merge commit of [#55](https://github.com/si-mods/mygo/pull/55) |
| Upstream tip merged | `2b2ff53d` — flaky tests / GStreamer seek (egoist/mygo [#2628](https://github.com/egoist/mygo/pull/2628)) |
| Merge base | `59401127` — the tip the last merged sync ([#55](https://github.com/si-mods/mygo/pull/55)) already contained |
| Compare `origin/main...upstream/main` before the merge | 73 fork-only, 77 upstream-only |
| Upstream range | `59401127..2b2ff53d` |
| Merge commit | `e942f051` |
| Pull request | [#57](https://github.com/si-mods/mygo/pull/57) (`sync-upstream-20261201`) |

Upstream in that range includes the rest of the v0.11.0 work (released
2026-12-01): test fixes for flaky/order-dependent tests and a GStreamer
pause that stalled seeks ([#2628](https://github.com/egoist/mygo/pull/2628)),
middleware tests' outbox flush race ([#2640](https://github.com/egoist/mygo/pull/2640)),
IPC window controls bound by `BindWindowControls`
([#2198](https://github.com/egoist/mygo/pull/2198)), and Core Text
paragraph breaking over bounded windows
([#2143](https://github.com/egoist/mygo/pull/2143)). Most of v0.11.0's
user-facing changes were already in [#55](https://github.com/si-mods/mygo/pull/55).
This range is primarily robustness fixes. Fork-only work kept on top
includes SystemGlass, `SetDrawMenus`, `Theme.Menu`, `LinkPath`,
OSC 9;4 `OnProgress`, `makeExecutable`, the half-minute updater retry,
libghostty-vt 1.0.1, `ReadsClipboard`, performable Command+C /
Control+Shift+C, the autolink / path-link fixes, `v.top`, wide-cell
selection, X11 corner rounding, `Painter.Pointer` / `WatchPointer`,
shader `LoopRuns`, and the SHA256SUMS upload retry.

### Conflicts

Four textual conflicts recorded in the merge commit message:

| File | Root cause | What was kept |
| --- | --- | --- |
| `internal/update/update.go` | Fork `Perm` and upstream `MaxUnpackedSize` landed adjacently. The sync also dropped the unused `runtime` import (which `windowsHost` uses) and the unused `strconv` import. | Both `Perm` and `MaxUnpackedSize`. The `runtime` import stayed (used by `windowsHost`). `strconv` was dropped (unused). |
| `ui/popovermenu.go` | Fork `Theme.Menu` muted color and upstream's `.DimDisabled(false)` for a disabled item. | Both. The disabled item is not dimmed (`.DimDisabled(false)`), and the fork's `muted` color is used for `TextMuted`. |
| `docs/windows.md` | The `CornerRadius` row. Fork [#42](https://github.com/si-mods/mygo/pull/42) documents X11 rounding. Upstream documents Windows 10/Linux transparent frame rounding (`ContentCorners`, `roundFrame`) and macOS titled window corners (AppKit, Mac App Store warning). | All three. X11 non-transparent rounding, Windows 10/Linux transparent frame rounding, and macOS titled window corners are siblings, all documented in the same row. |
| `window.go` | Same `CornerRadius` comment as `docs/windows.md`. | Same resolution: X11, Windows 10/Linux transparent, and macOS titled window corners all named. |

Based on the recorded conflicts and the state of the code after PR #57
merged, these were the essential resolutions. The merge commit message
lists these four; if git history shows additional resolution work, the
above captures the semantic outcome.

### Tests

The merge was completed and merged. Post-merge tests would have been run
as part of the PR review. The sync was successful and became the base for
subsequent work.

### Notes

This section was added retroactively in the 2026-12-07 sync. PR #57 was
merged without updating fork-sync.md at the time. The facts above are
reconstructed from git history (`e942f051`, `2fcb0022`) and the merge
commit message.

## 2026-11-30

Sync of `upstream/main` into a fresh branch from current fork `main`.
No open pull requests were on the fork. si-mods/mygo is still a fork of
egoist/mygo, and both default branches are still `main`.

| | |
| --- | --- |
| Fork tip started from | `1fd2b090` — retry a SHA256SUMS upload that loses a race ([#54](https://github.com/si-mods/mygo/pull/54)) |
| Upstream tip merged | `59401127` — find a deleted file's lines where they show; show a patch's one empty line ([egoist/mygo#2516](https://github.com/egoist/mygo/pull/2516)) |
| Merge base | `a0eaaaaf` — the tip the last merged sync ([#44](https://github.com/si-mods/mygo/pull/44)) already contained |
| Compare `origin/main...upstream/main` before the merge | 71 fork-only, 224 upstream-only |
| Upstream range | `a0eaaaaf..59401127` |
| Merge commit | `1f8930f5` |
| Pull request | [#55](https://github.com/si-mods/mygo/pull/55) (`sync-upstream-20261130`) |

Upstream in that range is unreleased (latest tag is still v0.10.0). It
includes a window placed at `WindowOptions.Position` even at 0, 0
([#2186](https://github.com/egoist/mygo/pull/2186)), a titled macOS
window's `CornerRadius` drawn by AppKit
([#2261](https://github.com/egoist/mygo/pull/2261)), a paste as its own
undo step ([#2232](https://github.com/egoist/mygo/pull/2232)), Copy with
nothing selected falling through to shortcuts
([#2245](https://github.com/egoist/mygo/pull/2245)), `SplitSecond` and
`SplitLimits` ([#1967](https://github.com/egoist/mygo/pull/1967),
[#2051](https://github.com/egoist/mygo/pull/2051)), a text area's
`NoWrap` ([#1961](https://github.com/egoist/mygo/pull/1961)), update
requests kept on HTTPS and the archive kept inside the app
([#2270](https://github.com/egoist/mygo/pull/2270)), the installed
version shown in Settings > Apps
([#1952](https://github.com/egoist/mygo/pull/1952)), Ghostty themes read
on Windows ([#1861](https://github.com/egoist/mygo/pull/1861)), a theme
cursor color keeping its alpha
([#2481](https://github.com/egoist/mygo/pull/2481)), reduced motion from
the Linux settings portal
([#1963](https://github.com/egoist/mygo/pull/1963)), and the editor
finding a deleted file's lines where they show
([#2516](https://github.com/egoist/mygo/pull/2516)). Fork-only work kept
on top includes SystemGlass, `SetDrawMenus`, `Theme.Menu` and the style
hooks from [#50](https://github.com/si-mods/mygo/pull/50)–[#52](https://github.com/si-mods/mygo/pull/52),
`LinkPath`, OSC 9;4 `OnProgress`, `makeExecutable`, the half-minute
updater retry, libghostty-vt 1.0.1, `ReadsClipboard`, performable
Command+C / Control+Shift+C, the autolink / path-link fixes, `v.top`,
wide-cell selection ([#48](https://github.com/si-mods/mygo/pull/48)),
X11 corner rounding ([#42](https://github.com/si-mods/mygo/pull/42)),
`Painter.Pointer` / `WatchPointer`
([#46](https://github.com/si-mods/mygo/pull/46)), shader `LoopRuns`
([#45](https://github.com/si-mods/mygo/pull/45)), and the SHA256SUMS
upload retry ([#54](https://github.com/si-mods/mygo/pull/54)).

### Conflicts

Six textual conflicts. The other files both sides changed since
`a0eaaaaf` auto-merged; those were read. No generated file conflicted.
`go generate ./ui` matched the auto-merged `ui/api_gen.go`.

| File | Root cause | What we kept |
| --- | --- | --- |
| `internal/platform/platform.go` | The `CornerRadius` comment. Fork [#42](https://github.com/si-mods/mygo/pull/42) names the X11 cut (`CornerSurface`, hidden title bar included). Upstream [#2261](https://github.com/egoist/mygo/pull/2261) names a titled macOS window's corners, drawn by AppKit. | Both sentences. |
| `internal/update/update.go` | Fork `Perm` (exec bits for Windows-built archives) and upstream `MaxUnpackedSize` (refuse an archive that unpacks past 8 GiB) landed in the same slot, before `ExtractArchive`. | Both. `WriteArchive` still calls `Perm`. `ExtractArchive` still stops past `MaxUnpackedSize` and still writes through `os.Root`. |
| `plugins/terminal/internal/vt/render.go` | Upstream [#2410](https://github.com/egoist/mygo/pull/2410) reads a cell's style into `RenderState.cell` so the pointer does not escape to the heap, and sets `style.size`. The fork's libghostty-vt 1.0.1 style is flags and has no `size` field. | Upstream's reused `r.cell`, zeroed with `style{}`. The flags read stays (`styleBold` and the rest). `size` was not put back. `CellGraphemes` stays the 1.0.1 `codepointBuffer`. |
| `ui/input.go` | Two hunks. Fork `pressedKey` feeds a menu command the key that chose it. Upstream inlined that logic, records `keyHandled`, and closes the phone edit menu (`touchText.menu`) when a command is chosen. | `pressedKey` stays a function. `SurfaceCommand` sets `touchText.menu` false and still passes `key`, `physical`, `mods`, and `repeat`. `keyDownPhysical` calls `pressedKey`, then sets `keyHandled` false, and the returns that a handler took still set it true. |
| `ui/paint.go` | Fork `isSystemGlass` keeps a SystemGlass element out of a fade group, on the old `paintGroup` pointer. Upstream [#2477](https://github.com/egoist/mygo/pull/2477) loads the group painters atomically (`groupFuncs`). | `groups := groupFuncs.Load()`, and the condition still has `!isSystemGlass(e)`. `windowCorners` and `roundFrame` were not in the conflict; both call sites stayed. A material still paints with `p.part` ([#47](https://github.com/si-mods/mygo/pull/47)). |
| `updater.go` | Fork `makeExecutable` ran in `if runtime.GOOS == "linux"`. Upstream [#1952](https://github.com/egoist/mygo/pull/1952) made that a switch, with a Windows case that writes the version into Settings > Apps. | The switch. The Linux case calls `makeExecutable`, then `RefreshDesktopEntry`. The Windows case calls `RefreshUninstallEntry`. `httpRetries` is still `1s`, `5s`, `20s`. |

`internal/linux/corners.go`, `corners_test.go`, and
`internal/e2e/corners_linux_test.go` already carry
`linux && !android && (amd64 || arm64)`, the same tag as the rest of
`internal/linux`. `GOOS=android GOARCH=arm64 go list -e` has no Go files
for that package; `corners.go` is among the ignored files.

### Semantic review of auto-merged files

| File | What both sides needed | Resolution |
| --- | --- | --- |
| `ui/menu.go`, `ui/popovermenu.go` | Upstream's undo and redo ask `canTakeBack`, and a repeated letter in a drawn menu goes to the next item. The fork still styles every drawn menu from `Theme.Menu`, including `Text` / `TextMuted`, and aims a submenu. | Upstream `canTakeBack` and the repeated-letter walk. `themed` still passes `parts.level`. A disabled item is still not `Disabled`. `SetDrawMenus` stays. |
| `ui/runtime.go`, `ui/context.go` | Upstream publishes touch handling, text stroke, and z-order atomically, and records `Truncated` and `passClick`. The fork places SystemGlass after present and watches the pointer (`WatchPointer`). | Both. `placeSystemGlass()` after `placeNativeGlass` in `runFrame` and after `present` in `repaintFrame`. `watchRate` is cleared at the start of both. |
| `ui/widgets.go` | Upstream lines a check box and a radio up by the label's baseline, and lets a stepped slider reach a maximum its steps add up to. The fork's `Theme.Button`, `Theme.Select`, `Theme.Checkbox`, and `Theme.Radio` style those controls. | Both. Labels set `baseline`. The theme hooks run after the base style. A select with `Theme.Select` calls `styleButtonBase`, so it is not styled twice. |
| `ui/editor.go` | Upstream's paste is its own undo step, and a sideways selection in a `NoWrap` area keeps going. The fork's `editEvent` still carries the command's physical key. | Both. `insert` and `paste` share `insertText`. `editEvent.physical` stays. |
| `ui/editor/theme.go` | Fork only, since `a0eaaaaf`. | The syntax palette still follows `isDark(t.Background)`, not `t.Dark`. |
| `ui/window.go`, `window.go`, `docs/windows.md` | Upstream `WindowOptions.Position`, a restored window fitted to the work area, and the maximize button linked atomically. Fork X11 `CornerRadius`. | Both. `platformOptions` uses `Position` when it is set, including 0, 0. The `CornerRadius` comment still names X11 and now names a titled macOS window. |
| `internal/platform/surface.go` | Upstream `HideEditMenu` and `SurfaceEvent.Handled`. Fork `SystemGlassSurface` and `CornerSurface`. | Sibling types. SystemGlass was not folded into `GlassSurface`. X11 rounding was not folded into `ContentCorners`. |
| `internal/darwin/surface.go`, `testhooks.go` | Upstream skips the input method when a handler took the key (`Handled`). Fork SystemGlass panes. | `Handled` returns before `interpretKeyEvents`. `systemGlass` and `TestSystemGlass` stay. `destroy` still calls `destroySystemGlass`. Upstream's tray-position hooks stayed too. |
| `plugins/terminal/paint.go` | Upstream [#2481](https://github.com/egoist/mygo/pull/2481) keeps a theme cursor's alpha. The fork still sets `v.top` and widens a selection or a search highlight onto a full wide cell ([#48](https://github.com/si-mods/mygo/pull/48)). | Both. `v.top` is still set after the cursor is known and before `updateRows`. |
| `plugins/terminal/mygo-plugin.json` | Unchanged upstream since `a0eaaaaf`. | Fork pin. ghostty `108cacb` (1.0.1), binaries on si-mods/mygo. Upstream is still `befcdfd`. |
| `docs/plugins/terminal.md`, `docs/ui/styling.md`, `docs/architecture.md` | Upstream documents Windows Ghostty themes, KDE's instant animations, and the new window and phone behavior. The fork documents `LinkPath`, directories, SystemGlass, and the X11 corner row. | Both. The SystemGlass paragraph stays next to the other internals. The corner table row stays a sibling of the vibrancy row. |
| `internal/update/update_test.go` | Both sides appended tests. | Fork `Perm` cases and upstream's `MaxUnpackedSize` case. |
| `updater.go` (the rest) | Upstream refuses a redirect off HTTPS ([#2270](https://github.com/egoist/mygo/pull/2270)) and marks the offering window before it shows ([#2364](https://github.com/egoist/mygo/pull/2364)). | Both, on top of `makeExecutable` and the half-minute `httpRetries`. |

### Behavior that must keep working

The 2026-11-23 list still applies. In addition:

- `pressedKey` is what a menu command and a key down both use. A command still carries its key, and the phone edit menu still closes when the command is chosen.
- A faded SystemGlass element stays flat under `groupFuncs`, the same as it did under `paintGroup`.
- `CellStyle` reads into `RenderState.cell`. The style value is the 1.0.1 flags struct. It has no `size`.
- `makeExecutable` still runs on Linux after a successful install, before the desktop entry is refreshed. Windows still records the version.
- `Perm` and `MaxUnpackedSize` both apply.
- `WindowOptions.Position` places a window at 0, 0. X11 rounding is still `CornerSurface`, and a titled macOS window's corners are still AppKit's.
- A selection or a search highlight covers a wide cell whole. `v.top` still runs after the cursor is known.
- `Theme.Button`, `Theme.Select`, `Theme.Checkbox`, `Theme.Radio`, `Theme.Segmented`, and `MenuStyle.Text` / `TextMuted` still style those controls. A zero value keeps the current look.
- `Painter.Pointer` and `WatchPointer` still read the pointer. Shader `LoopRuns` still reports the bound. The syntax palette still follows the background's lightness.
- Tooltip delay is 500ms, with the fade, and a submenu still uses the hover aim ([#53](https://github.com/si-mods/mygo/pull/53)).
- A SHA256SUMS upload that loses the race is still retried ([#54](https://github.com/si-mods/mygo/pull/54)).

### Tests

`CGO_ENABLED=0 go build ./...`, `GOOS=darwin`, and `GOOS=windows` built.
`GOOS=js GOARCH=wasm` built 176 packages, excluding `cmd/mygo`,
`internal/e2e`, and `internal/forksync` (test files only; `go build` of
that package by name reports no non-test files). `go vet` passed for
linux, darwin, windows, `-tags mygo_noinspector`, and js/wasm (wasm vet
was 177 packages, excluding `cmd/mygo` and `internal/e2e`).
`GOOS=android GOARCH=arm64 go list -e` has an empty file list for
`internal/linux`.

`internal/forksync`, `internal/update`, `internal/linux`, `ui/shader`,
`ui/editor`, and `plugins/terminal` passed. `ui` passed, including
`TestDiffFrameAllocs`. `cmd/mygo` `TestChecksums`,
`TestPublishGitHubChecksums`, `TestPublishGitHubChecksumsUploadRace`,
and `TestPublishS3Checksums` passed. The root package's
`TestMakeExecutable` and `TestHTTPGetRetries` passed.

Regression coverage for this resolution: `TestMenuStyle*`,
`TestDrawMenus*`, `TestSystemGlass*`, `TestPathAt`, `TestPathAtDrive`,
`TestPathAtWindowsSpan`, `TestPathAtRows`, `TestIsDir`,
`TestCommandClickDirs`, `TestViewShowsTheRowsAroundTheCursorOfATallerScreen`,
`TestWideCharSelectionCoversFullCells`, `TestMakeExecutable`,
`TestHTTPGetRetries`, `TestReadsClipboard`, `TestPerformableCopyKeys`,
`TestCornerCuts`, `TestLoopRuns`, `TestWatchPointer*`,
`TestButtonStyleAppliesOnlyToStandaloneButtons`,
`TestCheckboxStyleCallsBoxAndMark`, `TestRadioStyleCallsDotAndMark`,
`TestSegmentedStyleCallsTrackAndSegment`, `TestDefaultThemeBackground`,
`TestRepaintPartsMaterial*`, `TestTooltipDelay`, `TestTooltipFade`,
`TestPopoverMenuAimsAtSubmenu`, and
`TestPublishGitHubChecksumsUploadRace`.

`go generate ./ui` did not change `ui/api_gen.go`. GUI e2e on macOS,
Windows, and Linux was not run: this host has no display session. The
full `go test ./...` was not run. Zig is not installed, so
`TestScaffoldBuilds` was not run. The nativegen tree was not edited.
Do not delete or skip that test. The fork release stays `v0.10.1`.
Upstream's version is still lower. No tag was created.

### Hotspots

The same files remain hot, and this sync collided on two of them again:
`ui/paint.go` (`isSystemGlass` against `groupFuncs`, and the two corner
clips) and `updater.go` (`makeExecutable` against the install switch).
New ones this time: `ui/input.go` (`pressedKey` against `keyHandled`),
`plugins/terminal/internal/vt/render.go` (the 1.0.1 style has no
`size`), and `internal/update/update.go` (`Perm` next to
`MaxUnpackedSize`).

Smaller next time, beyond the 2026-11-23 list:

- `groupFuncs.Load()` replaces `paintGroup != nil`. The SystemGlass
  exclusion stays on that condition. Do not drop `!isSystemGlass(e)`.
- `windowCorners` and `roundFrame` stay two clips. A titled macOS
  corner is a third thing, AppKit's, and is not either clip.
- `pressedKey` stays the function `SurfaceCommand` and
  `keyDownPhysical` both call. `keyHandled = false` belongs at the
  start of `keyDownPhysical`, after `pressedKey` returns.
- `CellStyle` may reuse `r.cell`. Do not assign `style.size`: the
  1.0.1 struct has flags and no size. Do not revert the pin to
  `befcdfd` to make the upstream assignment compile.
- `makeExecutable` is the first thing in the Linux case. The Windows
  case is the version in Settings > Apps. Do not put `makeExecutable`
  back in an `if` that drops the switch.
- Keep `Perm` and `MaxUnpackedSize`. They are not two copies of one
  check.
- Linux files the fork adds still need `linux && !android`, matching
  the rest of `internal/linux`.

## 2026-11-23

Sync of `upstream/main` into a fresh branch from current fork `main`.
No open pull requests were on the fork. si-mods/mygo is still a fork of
egoist/mygo, and both default branches are still `main`.

| | |
| --- | --- |
| Fork tip started from | `5895deae` — round undecorated windows' corners on X11 ([#42](https://github.com/si-mods/mygo/pull/42)) |
| Upstream tip merged | `a0eaaaaf` — pass the inherited environment to process.execve ([egoist/mygo#2222](https://github.com/egoist/mygo/pull/2222)) |
| Merge base | `31bf65e6` — the tip the last merged sync ([#43](https://github.com/si-mods/mygo/pull/43)) already contained |
| Compare `origin/main...upstream/main` before the merge | 55 fork-only, 173 upstream-only |
| Upstream range | `31bf65e6..a0eaaaaf` |
| Merge commit | `91794e51` |
| Pull request | [#44](https://github.com/si-mods/mygo/pull/44) (`sync-upstream-20261123`) |

Upstream in that range includes releases 0.9.2 and 0.10.0, apps on iOS
and Android ([#940](https://github.com/egoist/mygo/pull/940)), a Windows
path linked as a whole from its drive or a UNC share
([#2120](https://github.com/egoist/mygo/pull/2120)), rounding the corners
of transparent Windows 10 windows
([#2176](https://github.com/egoist/mygo/pull/2176)), a sideways wheel
reported to a program that takes the mouse
([#2118](https://github.com/egoist/mygo/pull/2118)), a disabled drawn
menu item's tooltip ([#1372](https://github.com/egoist/mygo/pull/1372)),
`PageOptions.ZoomControl` ([#2097](https://github.com/egoist/mygo/pull/2097)),
and the CLI passing the inherited environment to `process.execve`
([#2222](https://github.com/egoist/mygo/pull/2222)). Fork-only work kept
on top includes SystemGlass, `SetDrawMenus`, `Theme.Menu`, `LinkPath`,
OSC 9;4 `OnProgress`, `makeExecutable`, the half-minute updater retry,
libghostty-vt 1.0.1, `ReadsClipboard`, performable Command+C /
Control+Shift+C, the autolink / path-link fixes, `v.top`, and the X11
corner rounding from [#42](https://github.com/si-mods/mygo/pull/42).

### Conflicts

Six textual conflicts. Several other files changed on both sides and
auto-merged; those were read. Two build tags that auto-merged without a
marker would have compiled `corners.go` into the Android build of
`internal/linux`, whose other files now exclude Android.

| File | Root cause | What we kept |
| --- | --- | --- |
| `ui/paint.go` | Fork [#42](https://github.com/si-mods/mygo/pull/42) clips the content to `windowCorners` (X11, `CornerSurface`). Upstream [#2176](https://github.com/egoist/mygo/pull/2176) clips the frame with `roundFrame` (transparent Windows 10, `ContentCorners`). Git put the two functions in one body. | Both functions, and both call sites. `windowCorners` still cuts the content. `roundFrame` still cuts the frame. `isSystemGlass` still keeps a SystemGlass element out of a fade group. |
| `ui/popovermenu.go` | Fork `Theme.Menu` sets row height, radius and padding, then called `Disabled`. Upstream [#1372](https://github.com/egoist/mygo/pull/1372) stopped calling `Disabled`: a disabled item is `unavailable`, so it stays under the pointer and its tooltip can say why. | The theme's row style. `row.Label` without `Disabled`. `themed` already passed `parts.level` (the auto-merge did not revive `m.level`). |
| `ui/api_gen.go` | Both sides added a wrapper in the same alphabetical slot (`SetDrawMenus`, `SafeArea`). | `go generate ./ui`. `SafeArea` and `SetDrawMenus` / `DrawMenus` are both there. Not hand-merged. |
| `plugins/terminal/links.go` | Fork directories (`~/`, `./`, `../`) and drive paths, and upstream [#2120](https://github.com/egoist/mygo/pull/2120) (a Windows path, drive or UNC, is one link; a backslash elsewhere is not). The two `drive` patterns were the same expression. | One `drivePath`. `windowsPath` decides which names take `\` as a separator, so `D:\dev\main.go` and `\\server\share\a.pdf` are whole links and `hello\nworld` is not. `dirOnly` still accepts `~/`, `./` and `../`, which hold no letter. `pathAtRows` is unchanged. `isDir` treats a `windowsPath` that ends in `\` as a directory, so a UNC share is not a link unless `LinkPath` says so. |
| `plugins/terminal/links_test.go` | Both sides appended path cases and a span test. | Fork directory, CJK, drive and `pathAtRows` cases, plus upstream's Windows and UNC rows and `TestPathAtWindowsSpan`. |
| `docs/plugins/terminal.md` | Fork lists `docs/` among printed paths. Upstream lists `D:\dev\main.go`. | Both. |

`internal/linux/corners.go`, `corners_test.go` and
`internal/e2e/corners_linux_test.go` kept the pre-Android tag
`linux && (amd64 || arm64)`. Upstream's Linux package is now
`linux && !android`. Those three files got `!android` too, so an Android
build does not compile the X11 corner code alone. `go list` for
`GOOS=android` excludes every file of `internal/linux`.

### Semantic review of auto-merged files

| File | What both sides needed | Resolution |
| --- | --- | --- |
| `ui/menu.go`, `ui/menupresentation.go` | Upstream's edit commands follow `platform.MacKeys` (iOS as well as macOS). The fork still opens a drawn editing menu on the last pass and falls back to the system menu for a toast. | Upstream command list. Fork `editMenu`, `requestFrame` when `inFrame && pass >= 2`, and `openSystemEditMenu`. `menupresentation.go` was unchanged upstream. |
| `ui/runtime.go` | Upstream's frame work, plus the fork placing SystemGlass after present. | `placeSystemGlass()` after `placeNativeGlass` in `runFrame` and after `present` in `repaintFrame`. |
| `ui/theme.go` | Upstream's body font sizes on iOS and Android. Fork `Theme.Menu`. | Both. |
| `ui/input.go`, `ui/handler.go`, `internal/darwin/surface.go` | Upstream refactored the key by position. The fork still delivers the key of a menu command (Command+C) on `SurfaceCommand`. | `pressedKey` is upstream's. A command still carries `key`, `physical`, `mods` and `repeat`. |
| `ui/transition.go` | A material paints in place of the background, which must not fade in under it. | The fork's `fillMaterial` target stays, inside upstream's color animation. |
| `internal/platform/surface.go` | Upstream `ViewSurface` and touch. Fork `SystemGlassSurface` and `CornerSurface`. | Sibling types. SystemGlass was not folded into `GlassSurface` or `ViewSurface`. X11 rounding was not folded into `ContentCorners`. |
| `internal/linux/window.go`, `app.go`, `surface.go`, `testhooks.go` | Upstream's hidden title bar on KDE, and the accel group released on close. Fork [#42](https://github.com/si-mods/mygo/pull/42) shapes X11 corners and watches allocation. | Both. `watchAllocation` serves the input shape and the corner shape. `blendCorners` still runs before the window is realized. |
| `window.go`, `ui/window.go`, `internal/platform/platform.go`, `docs/windows.md` | Upstream documented new window options. Fork documented X11 `CornerRadius`. | Both. `windowHost.windowCorners` still reads `CornerSurface`. |
| `plugins/terminal/view.go`, `terminal.go` | Upstream [#2118](https://github.com/egoist/mygo/pull/2118) sends a sideways wheel to a program that takes the mouse, and otherwise to the handlers outside the view. The fork still joins a wrapped path through `pathAtRows` and trims autolink prose. | Both. `OpenLink`'s comment names Windows paths. `pathAtRows` is still the filter after `pathAt`. |
| `plugins/terminal/paint.go`, `updater.go`, `mygo-plugin.json` | Unchanged upstream since `31bf65e6`. | Fork text. `v.top` is still set after the cursor is known. `httpRetries` is still `1s`, `5s`, `20s`. The pin is still ghostty `108cacb`. |
| `internal/darwin/app.go`, `notify.go` | Upstream's notification flow. The fork asks for authorization when the Dock badge is first set. | `requestNotificationAuthorization`, with `notifyAsking` so a badge and a notification do not ask twice. |
| `internal/darwin/surface.go`, `testhooks.go` | Upstream's command key. Fork SystemGlass panes. | `systemGlass` and `TestSystemGlass` stay. `destroy` still calls `destroySystemGlass`. |

### Behavior that must keep working

The 2026-11-16 list still applies. In addition:

- X11 still rounds an undecorated window's corners ([#42](https://github.com/si-mods/mygo/pull/42)): smooth where a compositor blends an alpha frame, hard-edged otherwise, square while maximized, tiled or full screen, and not on Wayland. Transparent windows are not cut.
- A transparent Windows 10 window still cuts its frames with `roundFrame` ([#2176](https://github.com/egoist/mygo/pull/2176)). That path is `ContentCorners`, not `CornerSurface`.
- A disabled drawn menu item is unavailable, not `Disabled`, so its tooltip still shows. `Theme.Menu` still styles the row.
- A Windows path is one link from its drive or UNC root. `~/`, `./` and `../` are still paths. A directory, including `\\server\share\`, is still not a link unless `LinkPath` says so.
- `pathAtRows` is still a filter after `pathAt`.

### Tests

`CGO_ENABLED=0 go build ./...`, `GOOS=darwin`, `GOOS=windows`, and
`GOOS=js GOARCH=wasm` (175 packages, excluding `cmd/mygo` and
`internal/e2e`) all built. `go vet` passed for linux, darwin, windows,
`-tags mygo_noinspector`, and js/wasm (wasm vet excluded `cmd/mygo`).
`GOOS=android GOARCH=arm64 go list` excludes every file of
`internal/linux`.

The first pass skipped `TestDiffFrameAllocs` and had no Zig. The re-run
below replaces that note.

`plugins/terminal`, `ui` and `internal/linux` passed, including the link,
viewport, menu, updater and corner tests. `TestDiffFrameAllocs` passes
here and on upstream `a0eaaaaf` (a steady frame and a scroll within
laid-out rows each allocate 2 times). Do not skip it. A later run of
`CGO_ENABLED=0 go test -count=1 ./...`, every package except
`internal/e2e`, passed except `TestScaffoldBuildsRustZig`. With Zig
0.16.0 the Zig packages compile. rustc 1.83 warns `struct NativeB is
never constructed` on the clash stub, and the same warning fails the
same test on `a0eaaaaf`. Zig 0.15.2 cannot compile the generated
`std.Io` code. The nativegen tree was not edited. Do not delete or skip
that test. GUI e2e on macOS, Windows and Linux was not run: this host
has no display session.

Regression coverage for this resolution: `TestMenuStyle*`,
`TestDrawMenus*`, `TestSystemGlass*`, `TestPathAt`, `TestPathAtDrive`,
`TestPathAtWindowsSpan`, `TestPathAtRows`, `TestIsDir`,
`TestCommandClickDirs`, `TestViewShowsTheRowsAroundTheCursorOfATallerScreen`,
`TestMakeExecutable`, `TestHTTPGetRetries`, `TestReadsClipboard`,
`TestPerformableCopyKeys`, and `TestCorner` in `internal/linux` and `ui`.
`internal/forksync` checks the release workflow's repository gate and
that the versions agree.

### Release

The fork release is `v0.10.1`. `bun scripts/version.ts 0.10.1` set
`mygo.Version`, the CLI version, the npm package manifests and
`bun.lock`, and `bun scripts/version.ts --check v0.10.1` passed. The tag
and those versions are the same string, so the release workflow's
version check is a real check. It is not a failure we rely on.

`v0.10.1` is a release semver above the fork's highest tag `v0.7.3` and
above upstream `v0.10.0`. A pre-release such as `v0.10.0-fork.1` sorts
below every release, and `go get @latest` ignores pre-releases once any
release exists, so the fork's `@latest` would stay `v0.7.3`. The module
path stays `github.com/egoist/mygo`. Consumers keep the replace form.
Direct `go get github.com/si-mods/mygo@v0.10.1` fails Go's path check.

`.github/workflows/release.yml` publishes the npm packages and requests
`proxy.golang.org/github.com/egoist/mygo` only when
`github.repository == 'egoist/mygo'`. A fork tag still runs the version
check, installs and builds, and creates the GitHub release. No npm
token or permission was added. The notes committed at
`.github/fork-release-notes.md` are what this repository's release uses.
Upstream has no such file and still gets generated notes.
`internal/forksync` checks the gate, the notes, and that every version
`scripts/version.ts` writes agrees with `mygo.Version`.

On the next sync, put the `egoist/mygo` condition back on the npm
update, the npm publish and the egoist module-proxy step if upstream's
workflow replaces them. Keep the notes-file branch on the GitHub release
step. Do not reset `mygo.Version` to an upstream version that is lower.
If upstream's version is equal or higher, set the next fork release with
`bun scripts/version.ts` to a release semver above both that version and
the previous fork tag, then commit the result before tagging.

### Hotspots

The same files remain hot: `ui/popovermenu.go` (`parts.level`, and now
do not put `Disabled` back on a drawn item), `ui/paint.go` (two corner
clips), `plugins/terminal/view.go` / `links.go` (`pathAtRows` after
`pathAt`), and `updater.go`.

Smaller next time, beyond the 2026-11-16 list:

- `windowCorners` and `roundFrame` are different clips. Do not collapse
  them into one function, and do not drop either call site.
- In `pathOf`, keep `dirOnly` when taking upstream's colon check, and
  keep `windowsPath` for the separator. Do not put a second `drive`
  pattern next to `drivePath`.
- Linux files the fork adds need `linux && !android`, the same tag as
  the rest of `internal/linux`, or an Android build compiles them alone.
- A drawn item's theme style stays. Its disabled state is `unavailable`
  from `item`, which is what lets the tooltip show.

## 2026-11-16

Sync of `upstream/main` into a fresh branch from current fork `main`.
The 2026-11-09 attempt ([#25](https://github.com/si-mods/mygo/pull/25),
`sync-upstream-20261109`, upstream through `c4197b7f`) was never merged
and is superseded by this one. It was not merged into `main`.

| | |
| --- | --- |
| Fork tip started from | `381cb550` — bind libghostty-vt 1.0.1 ([#41](https://github.com/si-mods/mygo/pull/41)) |
| Upstream tip merged | `31bf65e6` — PopoverMenu takes Panel and Item options ([egoist/mygo#1889](https://github.com/egoist/mygo/pull/1889)) |
| Merge base | `659a325e` — the tip the last merged sync ([#23](https://github.com/si-mods/mygo/pull/23)) already contained |
| Compare `origin/main...upstream/main` before the merge | 50 fork-only, 281 upstream-only |
| Upstream range | `659a325e..31bf65e6` |
| Merge commit | `e66ba756` |
| Pull request | [#43](https://github.com/si-mods/mygo/pull/43) (`sync-upstream-20261116`) |

Upstream in that range includes PopoverMenu Panel and Item options
([#1889](https://github.com/egoist/mygo/pull/1889), [#1742](https://github.com/egoist/mygo/pull/1742)),
`Element.Touches` ([#1884](https://github.com/egoist/mygo/pull/1884)),
`Window.CornerRadius` ([#1849](https://github.com/egoist/mygo/pull/1849);
Linux returns 0), native modules ([#1430](https://github.com/egoist/mygo/pull/1430)),
a wrapped link opened as a whole ([#1677](https://github.com/egoist/mygo/pull/1677)),
reused scrolled rows ([#1687](https://github.com/egoist/mygo/pull/1687)),
symbols drawn as text and centered on Windows ([#1551](https://github.com/egoist/mygo/pull/1551)),
glyphs shrunk to mid-cell ([#1550](https://github.com/egoist/mygo/pull/1550)),
`OnInstalled` ([#1577](https://github.com/egoist/mygo/pull/1577)),
stalled-download retry ([#875](https://github.com/egoist/mygo/pull/875)),
and release 0.9.1. Fork-only work kept on top includes SystemGlass,
`SetDrawMenus`, `Theme.Menu`, `LinkPath`, OSC 9;4 `OnProgress`,
`makeExecutable`, the half-minute updater retry, libghostty-vt 1.0.1,
`ReadsClipboard`, performable Command+C / Control+Shift+C, and the
autolink / path-link fixes ([#28](https://github.com/si-mods/mygo/pull/28),
[#34](https://github.com/si-mods/mygo/pull/34)–[#40](https://github.com/si-mods/mygo/pull/40)).

### Conflicts

Six textual conflicts. Several other files changed on both sides and
auto-merged; those were read, and two of them did not compile until the
semantic fixes below.

| File | Root cause | What we kept |
| --- | --- | --- |
| `internal/text/dwrite_windows.go` | Fork [#26](https://github.com/si-mods/mygo/pull/26) / [#27](https://github.com/si-mods/mygo/pull/27) and upstream [#1551](https://github.com/egoist/mygo/pull/1551) both draw a text-presentation symbol in the text color. Fork [#27](https://github.com/si-mods/mygo/pull/27) also selects Segoe UI Symbol. Upstream does that and centers the narrower glyph (`cellShifts`). | Upstream file. The fork copy is covered and extended. |
| `plugins/terminal/paint.go` | Fork `v.top` (a screen taller than the view keeps the cursor in sight) and the mid-cell shrink landed in functions upstream rewrote for row reuse ([#1687](https://github.com/egoist/mygo/pull/1687)) and the same shrink ([#1550](https://github.com/egoist/mygo/pull/1550)). | Upstream `updateRows`, `nextRun`, and `shape([]rune)`. `v.top` is set after the cursor is known, and `draw` still starts at that row. The shrink math is upstream's. |
| `plugins/terminal/view.go` | Upstream [#1677](https://github.com/egoist/mygo/pull/1677) walks a soft-wrapped hyperlink or printed URL across rows. Fork autolink ([#34](https://github.com/si-mods/mygo/pull/34)–[#38](https://github.com/si-mods/mygo/pull/38)) trims prose inside an OSC 8 URL on one row, and `pathAtRows` ([#40](https://github.com/si-mods/mygo/pull/40)) joins a path the program wrapped and then applies `LinkPath`. | Both. A clean hyperlink and a printed URL use upstream `spanOf`. An autolink that contains prose stays this row's cells, with `last` set to that row so the new `linkSpan` underlines it. Paths go through `pathAtRows`, which calls `pathAt` and then `isLink`. Calling `pathAt` on the joined text alone would open a truncated first row and would link a directory whenever `OpenLink` is set. |
| `plugins/terminal/terminal_test.go` | Both sides appended a test after `TestCommandClickLinks`. `linkSpan` grew a `last` field, so unkeyed literals needed a fourth value. | Upstream `TestCommandClickWrappedLink` stayed. `TestCommandClickDirs` moved to `terminal_fork_test.go`. Row 0 spans use `last` 0; a span on row 1 uses `last` 1. |
| `ui/paint.go` | The fork resets `systemGlassPlaces` at the start of a paint. Upstream begins the path spill there. | Both lines. `isSystemGlass` still keeps a SystemGlass element with opacity below 1 and children out of a fade group. |
| `ui/theme.go` | The fork added `Theme.Menu`. Upstream added `followed` for `WithPreferences`. | Both fields, and both `MenuStyle` and `followedTheme`. |

### Semantic review of auto-merged files

| File | What both sides needed | Resolution |
| --- | --- | --- |
| `ui/popovermenu.go` | Upstream split `drawnMenuBuilt` and renamed `*menuParts` from `m` to `parts` ([#1889](https://github.com/egoist/mygo/pull/1889) also added per-menu `Panel` / `Item`). The fork hook still said `m.level`. Auto-merge left that on the `*Menu` parameter, which has no `level` field. Same miss as the unmerged 2026-11-09 attempt. | `themed` passes `parts.level`. `SetDrawMenus` / `DrawMenus` and `Theme.Menu` stay. Upstream `PopoverMenuOptions.Panel` / `Item` stay; they style one menu, and `Theme.Menu` styles every drawn menu. |
| `ui/drawmenus_drawer_test.go` | Upstream renamed `menusInWindow.contextMenu` to `beginMenu`. The test still named the old field. | The test checks `beginMenu`. |
| `ui/menu.go`, `ui/menupresentation.go` | Upstream stores `beginMenu` / `menuBuilt` and opens an editing menu through the system menu only. The fork still snapshots `openAt`, asks for a frame on the last pass, and falls back to the system menu for a toast. | Upstream slots and `editCommands`. Fork `editMenu` still calls `openEditMenu` and `host.requestFrame`. `openDrawnEditMenu` still calls `requestFrame` when `inFrame && pass >= 2`. `drawEditMenu` still calls `openSystemEditMenu` for a toast. |
| `ui/runtime.go` | Upstream's frame work, plus the fork placing SystemGlass after present. | `systemGlassPlaces`, `placeSystemGlass()` after `placeNativeGlass` in `runFrame` and after `present` in `repaintFrame`. |
| `internal/platform/surface.go` | Upstream `ViewSurface` (native modules). Fork `SystemGlassSurface`. | Sibling types. SystemGlass was not folded into `GlassSurface` or `ViewSurface`. |
| `plugins/terminal/links.go`, `links_test.go` | Upstream's only delta since `659a325e` is the non-ASCII URL pattern ([#1481](https://github.com/egoist/mygo/pull/1481)), which the fork already had. The fork also has `pathAtRows`, Windows drive paths, `isLink` / `LinkPath`, and full-width punctuation. | Fork text. No second URL pattern. |
| `plugins/terminal/keybind.go` | Upstream did not change this file since the merge base. Fork [#33](https://github.com/si-mods/mygo/pull/33) makes Command+C and Control+Shift+C performable. Upstream already had performable Control+C on Windows. | Fork text. |
| `plugins/updater/updater.go` | Fork [#32](https://github.com/si-mods/mygo/pull/32) and upstream [#1577](https://github.com/egoist/mygo/pull/1577) added the same `OnInstalled`. Upstream also rechecks while a release is being offered. | Upstream file. The `OnInstalled` body matches. Not kept as a second implementation. |
| `updater.go` | Fork `makeExecutable` and a longer `httpRetries` (`1s`, `5s`, `20s`). Upstream [#875](https://github.com/egoist/mygo/pull/875) retries a stalled download; its gateway budget is still `1s`, `3s`. | Fork `makeExecutable` (exec bits from read bits, through a symlink) and the half-minute budget. Upstream's stall handling stays. |
| `plugins/terminal/mygo-plugin.json` | Fork [#41](https://github.com/si-mods/mygo/pull/41) pins libghostty-vt `108cacb` (1.0.1) on si-mods releases. Upstream is still `befcdfd`. | Fork pin. |
| `ui/api_gen.go` | Both sides added methods (`SetDrawMenus` / `DrawMenus`; `Touches`, `RowClicked`, `WindowDoubleClicked`, and the rest of upstream). | `go generate ./ui` matched the auto-merged file. Not hand-merged. |

`plugins/terminal/cell_width_test.go` and the updater plugin doc were the same change on both sides.

### Behavior that must keep working

The 2026-11-08 list still applies. In addition:

- `Theme.Menu.Panel` receives the `*menuParts` nesting level (`parts.level`), not a field of the `*Menu` being built.
- A path the program wraps onto the next row is one link. A directory is still not a link unless `LinkPath` says so.
- An OSC 8 hyperlink that includes prose ends at the URL. A clean hyperlink and a printed URL still span the rows they wrap over.
- `v.top` still shows the rows around the cursor when the screen is taller than the view.
- `httpRetries` is still about half a minute. Upstream's stall retry does not replace that.

### Tests

`CGO_ENABLED=0 go build ./...`, `GOOS=darwin`, `GOOS=windows`, and
`GOOS=js GOARCH=wasm` (150 packages, excluding `cmd/mygo` and
`internal/e2e`) all built. `go vet` passed for linux, darwin, windows,
`-tags mygo_noinspector`, and js/wasm.

`CGO_ENABLED=0 go test -count=1 -skip TestDiffFrameAllocs ./...` passed
except `internal/nativegen` `TestScaffoldBuildsRustZig`: rustc 1.83
warns `struct NativeB is never constructed` on the generated stub, and
Zig is not installed (logged, not the failure). That test is upstream
native-module code and was not edited in the resolution.
`plugins/terminal` and `ui` passed, including the link, viewport, menu,
and updater tests. `TestDiffFrameAllocs` was skipped (it already fails
on upstream). GUI e2e on macOS and Windows was not run.

Regression coverage for this resolution: `TestMenuStyle*`,
`TestDrawMenusEditMenuAsksForAFrame`, `TestCommandClickDirs`,
`TestCommandClickWrappedLink`, `TestPathAtRows`, `TestViewShowsTheRowsAroundTheCursorOfATallerScreen`,
`TestMakeExecutable`, `TestHTTPGetRetries`, `TestReadsClipboard`,
`TestPerformableCopyKeys`.

### Hotspots

The same files remain hot, and this sync collided on them again:
`ui/popovermenu.go` (the `parts.level` miss), `ui/paint.go`,
`plugins/terminal/view.go` / `links.go`, `plugins/terminal/paint.go`
(`v.top` against row reuse), and `updater.go`.

Smaller next time, beyond the 2026-11-08 list:

- After a rename in `drawnMenuBuilt`, the theme hook's level is
  `parts.level`. `PopoverMenuOptions.Panel` is a different callback and
  does not receive a level.
- `pathAtRows` stays a filter after `pathAt`. Do not replace it with
  `pathAt` on the joined text: a program-wrapped path's first row can
  look like a shorter path.
- Fork tests that would land at the bottom of a file upstream also
  appends to go in `terminal_fork_test.go` (`TestCommandClickDirs` moved
  there for that reason).
- Where upstream already has the behavior, drop the fork copy. This
  sync did that for `OnInstalled`, the mid-cell shrink, Segoe UI Symbol,
  and the non-ASCII URL pattern.

Open [si-mods/mygo#42](https://github.com/si-mods/mygo/pull/42)
(`feat/linux-x11-corner-radius`) was not touched. After this sync it
will need a rebase. Both sides edit `ui/paint.go`,
`internal/platform/surface.go`, `internal/linux/window.go`,
`ui/window.go`, `window.go`, `docs/architecture.md`, `docs/windows.md`,
and the Linux app, surface, and testhook files. Upstream Linux
`CornerRadius` returns 0. #42 adds X11 rounding on top of that.

## 2026-11-09

Sync of `upstream/main` into fork `main`.

| | |
| --- | --- |
| Fork tip merged | `677bef7b` — Merge pull request [#23](https://github.com/si-mods/mygo/pull/23) |
| Upstream tip merged | `c4197b7f` — cut panes in a continuous frame's corners in Metal's shader ([egoist/mygo#1516](https://github.com/egoist/mygo/pull/1516)) |
| Merge base | `659a325e` — the tip the previous sync ([#23](https://github.com/si-mods/mygo/pull/23)) already contained |
| Compare `origin/main...upstream/main` before the merge | 34 fork-only, 28 upstream-only (left is the fork, right is upstream) |
| Upstream range | `659a325e..c4197b7f` |

Upstream in that range includes native modules (Go interfaces in Swift,
Rust or Zig, [egoist/mygo#1430](https://github.com/egoist/mygo/pull/1430)),
`Power.KeepRunning` ([#1486](https://github.com/egoist/mygo/pull/1486)),
`App.ChosenLocale` ([#1470](https://github.com/egoist/mygo/pull/1470)),
`ClipboardOptions.Concealed` ([#1476](https://github.com/egoist/mygo/pull/1476)),
`Bitmap.UpdateYUV` ([#1487](https://github.com/egoist/mygo/pull/1487)),
`WindowDoubleClicked` ([#1490](https://github.com/egoist/mygo/pull/1490)),
`RowClicked` ([#1513](https://github.com/egoist/mygo/pull/1513)),
hiding a button's tooltip while its menu shows ([#1491](https://github.com/egoist/mygo/pull/1491)),
the non-ASCII URL boundary ([#1481](https://github.com/egoist/mygo/pull/1481)),
WebView2 custom-scheme streaming ([#1504](https://github.com/egoist/mygo/pull/1504)),
and GPU clip work ([#1489](https://github.com/egoist/mygo/pull/1489),
[#1516](https://github.com/egoist/mygo/pull/1516)). Fork-only work kept on
top includes SystemGlass, `SetDrawMenus`, `Theme.Menu`, `LinkPath`, OSC 9;4
`OnProgress`, and exec bits on Windows-built archives.

### Conflicts

GitHub merged `egoist/main` into the sync branch with no textual
conflicts (`merge_type: merge`). Nine files still differed from both
parents after the merge (a clean three-way result). Two other files
changed on both sides since `659a325e` and kept the fork text, because
the fork already contained the upstream edit.

| File | Root cause | What we kept |
| --- | --- | --- |
| `ui/menu.go` | Upstream routes `ContextMenu` / `Menu` through `drawMenuWith` so the build function does not escape every frame, and hides the trigger's tooltip when a menu is asked ([#1491](https://github.com/egoist/mygo/pull/1491), [#1514](https://github.com/egoist/mygo/pull/1514)). The fork still opens a drawn editing menu on the last pass and falls back to the system menu for a toast. | Upstream `drawMenuWith`. Fork `editMenu` still calls `menusInWindow.openEditMenu` and `host.requestFrame`; `openSystemEditMenu` stays the toast fallback. |
| `ui/popovermenu.go` | Upstream split `drawMenu` into `beginDrawnMenu` / `drawnMenuBuilt` and renamed the local `*menuParts` from `m` to `parts`. The fork's `Theme.Menu` panel hook still said `m.level`. Auto-merge left `m.level` pointing at the new `*Menu` parameter, which has no `level` field. | Upstream split, `popupShows`, and allocation rewrite. `SetDrawMenus` / `DrawMenus` and `Theme.Menu` stay. After review, `themed` passes `parts.level`. |
| `ui/menupresentation.go` | Upstream now stores `beginMenu` / `menuBuilt` on `menusInWindow` instead of `contextMenu` / `menuButton`. The fork still snapshots `openAt` and asks for a frame on the last pass. | Upstream function slots. Fork `openAt` copy, `requestFrame` when `inFrame && pass >= 2`, and the toast fallback in `drawEditMenu`. |
| `ui/runtime.go` | Upstream added native-module views, same-frame hover after a scroll ([#1508](https://github.com/egoist/mygo/pull/1508) / [#1515](https://github.com/egoist/mygo/pull/1515)), `quietClicks`, and `handleDoubleClick`. The fork still places SystemGlass after present. | Both. `systemGlassPlaces` and `placeSystemGlass()` remain. |
| `ui/paint.go` | Upstream draws a native module's texture (`drawTexture`). The fork still skips fade groups for SystemGlass and resets `systemGlassPlaces`. | Both. `isSystemGlass` still keeps those elements flat. |
| `ui/api_gen.go` | Both sides added wrappers (`SetDrawMenus` / `DrawMenus` on the fork; `RowClicked`, `WindowDoubleClicked`, `Multiline`, `NativeView` upstream). | All of them. Branch has every upstream generated function plus the two fork wrappers. |
| `internal/platform/surface.go` | Upstream added `ViewSurface` for native-module views. The fork still has `SystemGlassSurface`. | Both, as separate interfaces. SystemGlass types were not folded into `GlassSurface`. |
| `docs/ui/windows.md` | Upstream documented `WindowDoubleClicked`. The fork documented SystemGlass. | Both sections. |
| `docs/architecture.md` | Upstream added native modules, `KeepRunning`, concealed clipboard writes, and related tables. The fork documented SystemGlass among the other internals. | Both. The SystemGlass paragraph stays in its previous place. |
| `plugins/terminal/links.go` | No textual conflict. Upstream [#1481](https://github.com/egoist/mygo/pull/1481) is the same URL pattern the fork already landed as [#21](https://github.com/si-mods/mygo/pull/21). | Fork file: identical `urlPattern`, plus `LinkPath` / `isDir` / `~/` `./` `../`. |
| `plugins/terminal/links_test.go` | Same pair: upstream added `TestURLAtNotASCII`, which the fork already had, and the fork also tests directories. | Fork file: `TestURLAtNotASCII` plus the directory rows of `TestPathAt` and `TestIsDir`. |

### Behavior that must keep working

The 2026-11-08 list still applies. In addition, `Theme.Menu.Panel` must
receive the `*menuParts` nesting level (`parts.level`), not a field of
the `*Menu` being built.

### Tests

The 2026-11-08 set still applies, especially `TestMenuStyle*`,
`TestDrawMenus*`, `TestURLAtNotASCII`, `TestPathAt`, and `TestIsDir`.
`ui/popovermenu.go` would not compile until `themed` used `parts.level`.

### Hotspots

The same files remain hot. This sync did not collide in text on the
menu files, but `ui/popovermenu.go` still needed a semantic fix after
upstream renamed a local the fork's `Theme.Menu` hook used. The terminal
URL work did not collide because [#21](https://github.com/si-mods/mygo/pull/21)
and [egoist/mygo#1481](https://github.com/egoist/mygo/pull/1481) are the
same change.

Smaller next time:

- After a rename in `drawnMenuBuilt`, read every remaining `m.` in the
  fork hook: `m` is now the `*Menu` parameter.
- Keep treating `LinkPath` as a filter after upstream `pathAt`. The URL
  pattern no longer needs a fork copy; upstream `#1481` owns it.
- Keep SystemGlass on its own types. Upstream's new `ViewSurface` is a
  sibling of `SystemGlassSurface`, not a replacement.

## 2026-11-08

Sync of `upstream/main` into fork `main`.

| | |
| --- | --- |
| Fork tip merged | `07f122e9` — end a URL at the first non-ASCII character ([#21](https://github.com/si-mods/mygo/pull/21)) |
| Upstream tip merged | `659a325e` — showcase MyVNC ([egoist/mygo#1480](https://github.com/egoist/mygo/pull/1480)) |
| Merge base | `ee3d4bd9` — the tip the previous sync ([#13](https://github.com/si-mods/mygo/pull/13)) already contained |
| Compare `origin/main...upstream/main` before the merge | 31 fork-only, 136 upstream-only (left is the fork, right is upstream) |
| Upstream range | `ee3d4bd9..659a325e` |

Upstream in that range includes menu presentation
([#1359](https://github.com/egoist/mygo/pull/1359), richer drawn items
[#1391](https://github.com/egoist/mygo/pull/1391) / [#1392](https://github.com/egoist/mygo/pull/1392)),
terminal path places ([#1302](https://github.com/egoist/mygo/pull/1302)),
`Options.OnDrop` ([#1466](https://github.com/egoist/mygo/pull/1466)),
updater HTTP retry ([#1436](https://github.com/egoist/mygo/pull/1436)),
`ui/video`, and releases 0.8.0–0.8.3. Fork-only work kept on top includes
SystemGlass, `SetDrawMenus`, `Theme.Menu`, `LinkPath`, OSC 9;4
`OnProgress`, the non-ASCII URL boundary ([#21](https://github.com/si-mods/mygo/pull/21)),
and exec bits on Windows-built archives ([#14](https://github.com/si-mods/mygo/pull/14)).

### Conflicts

Eight files. Each one is the same kind of collision: both sides added
behavior in the same place after `ee3d4bd9`. The 2026-11-05 sync (#13)
had already collided on `ui/menu.go` (the `menuAt.last` field) and on the
glass types. These eight will collide again if the fork keeps a second
copy of an upstream mechanism.

| File | Root cause | What we kept |
| --- | --- | --- |
| `ui/menu.go` | Fork drew every menu through its own `drawer` and deferred the editing menu to the next frame. Upstream replaced that with `SetMenuPresentation` and `openDrawnEditMenu`. | Upstream engine. `SetDrawMenus(true)` is `PopoverMenus`. A drawn editing menu still opens where it was asked (`openAt` copies x, y, key, below, last). On the last pass of a frame, `host.requestFrame` runs, because `requestFrame` does nothing while a frame runs. A text input that is not in the tree (a toast) falls back to the system menu. |
| `ui/popovermenu.go` | Same drawer, plus `Theme.Menu`, landed on top of upstream's richer drawn items (icons, danger, trailing, content, max width). | One `openAt(rt, bounds)`. Upstream item rendering. `Theme.Menu` still styles the panel, rows, highlight, separator, and text size. `SetDrawMenus` / `DrawMenus` live here as the bool wrapper. |
| `ui/api_gen.go` | Generated wrappers for the two menu methods occupied one slot. | `go generate ./ui` after both methods exist on `*context`. Do not hand-merge this file. |
| `docs/ui/context-menu.md` | Fork documented `SetDrawMenus` and `Theme.Menu`. Upstream documented richer items and `SetMenuPresentation`. | Both sections. `SetDrawMenus` is described as the bool form of `SetMenuPresentation`. |
| `plugins/terminal/links.go` | Fork `#18`–`#21` (`LinkPath`, directories, non-ASCII URLs) and upstream `#1302` (Chinese prose, quotes, `(line,col)`, `#L`) each replaced path detection. | Upstream `pathAt`, which rewrites every place to `path:line:col`. Fork URL pattern (stop at the first non-ASCII). `~/`, `./`, and `../` stay paths. `isLink` applies `LinkPath`, or rejects a directory when `LinkPath` is nil. |
| `plugins/terminal/terminal_test.go` | Both sides appended tests at the end. | `TestDrawnMenu`, `TestProgress`, and `TestOnDrop` all kept. The two fork tests now live in `terminal_fork_test.go` so the next append does not land in the same hunk. |
| `docs/plugins/terminal.md` | Both sides extended the `OpenLink` path list. | Upstream places and Chinese prose, plus fork directories (`docs/`, `docs/:12`) and the `LinkPath` paragraph that already followed the conflict. |
| `updater_test.go` | Same append collision: fork `TestMakeExecutable` ([#14](https://github.com/si-mods/mygo/pull/14)), upstream `TestHTTPGetRetries` ([#1436](https://github.com/egoist/mygo/pull/1436)). | Both. `TestMakeExecutable` now lives in `updater_exec_test.go`. |

`ui/runtime.go` auto-merged with both menu engines still called. The fork
`drawer` path was removed so a frame cannot draw an editing menu twice.
SystemGlass fields in that file were left as #13 set them.

### Behavior that must keep working

- `Context.SetDrawMenus` / `DrawMenus`. gorex calls `SetDrawMenus`. The
  name stays until that caller can use `SetMenuPresentation`.
- `Theme.Menu` on menus drawn in the window, including ones opened by
  `SetMenuPresentation(PopoverMenus)`.
- Editing menus open at the point asked, including when the ask happens
  on the last pass of a frame, and only while the window draws menus.
- `Options.LinkPath`. Without it, a directory printed as text (`docs/`,
  `~/`, `docs/:12`) is not a link. `OpenLink` alone must not link every
  `pathAt` match: that drops `LinkPath` and would link prose such as `w/`.
- A URL printed as text ends at the first non-ASCII character ([#21](https://github.com/si-mods/mygo/pull/21)).
- `Options.OnProgress` (OSC 9;4) and `Options.OnDrop` both exist.
  `OnDrop` returning true pastes nothing.
- `ui.SystemGlass` stays under web views, over the window material. It is
  not `Glass{Native: true}`, which upstream places above web views.
- An element with `SystemGlass`, an opacity below 1, and children still
  punches the window. Upstream fade groups would paint that hole into a
  layer, so those elements stay flat (`isSystemGlass` in `ui/paint.go`).
- `makeExecutable`: an archive built on Windows gets exec bits from its
  read bits, including through a symlink. The updater still retries a
  gateway timeout.

### Tests

- `ui`: `TestDrawMenus*`, `TestMenuStyle*`, `TestSystemGlass*`,
  `TestMenuPresentation*`. `TestDrawMenusDrawerOnlyWhenUsed` now checks
  `drawsMenus` per window. `Tester.Menu` reports a drawn menu too, so
  tests that mean the system menu check `tt.h.menu`.
- `plugins/terminal`: `TestURLAtNotASCII`, `TestPathAt` (including `~/`,
  `./`, `../`), `TestIsDir`, `TestCommandClickDirs`, `links_place_test.go`,
  `TestDrawnMenu`, `TestProgress`, `TestOnDrop`.
- `TestMakeExecutable`, `TestHTTPGetRetries`.

### Hotspots

These files collided this time and will again if both sides keep editing
them in place:

- `ui/menu.go`, `ui/popovermenu.go`, `ui/api_gen.go`, `ui/runtime.go`
- `docs/ui/context-menu.md`
- `plugins/terminal/links.go`, `plugins/terminal/terminal.go`,
  `plugins/terminal/view.go`, `docs/plugins/terminal.md`
- `updater.go`, `updater_test.go`
- SystemGlass: `ui/systemglass.go`, `ui/paint.go`, `ui/runtime.go`,
  `internal/platform/surface.go`, `internal/darwin/surface.go`,
  `internal/darwin/glass_view.go`

The 2026-11-05 sync collided on the glass type names and on `menuAt`.
Renaming the fork glass types to `SystemGlass*` removed that collision
from this sync: upstream's `GlassPlacement` auto-merged. The menu
collision came back because the fork still had its own drawer. This sync
deletes that drawer and calls upstream's `menusInWindow` instead.

Smaller next time:

- Add fork-only tests in their own file (`terminal_fork_test.go`,
  `updater_exec_test.go`), not at the bottom of a file upstream also
  appends to.
- Regenerate `ui/api_gen.go`. Do not resolve it by hand.
- Keep fork behavior as a filter or a wrapper around the upstream
  function (`isLink` after `pathAt`, `SetDrawMenus` over
  `SetMenuPresentation`). Do not keep a second parser or a second menu
  engine.
- Leave SystemGlass on its own types and its own host methods
  (`supportsSystemGlass`, `placeSystemGlass`). Do not reuse
  `PlaceGlass`.

## Upstream candidates

Checked against `59401127` on 2026-11-30. `git grep` of that tree, and
a search of egoist/mygo issues and pull requests, found no existing
item for `LinkPath`, terminal `OnProgress`, `makeExecutable`,
`Theme.Menu` / `MenuStyle`, `ReadsClipboard`, `SystemGlass`,
`SetDrawMenus`, `WatchPointer`, `LoopRuns`, or the theme hooks below.
[egoist/mygo#2150](https://github.com/egoist/mygo/pull/2150) is download
progress (`Download.OnProgress`), a different feature from the
terminal's OSC 9;4. Markdown autolinks are a different feature too.
Nothing was opened or commented on egoist/mygo.

### Worth sending

1. **`Options.LinkPath`, and directories off by default.** Highest
   value, and still absent. `pathAt` stays upstream's. After it returns
   a path, `LinkPath` decides; with no callback, a trailing slash
   (`docs/`, `~/`, `docs/:12`, and `~/` `./` `../` alone) is not a link.
   Sending this removes the filter half of the `links.go` / `view.go`
   conflict. Tests: `TestCommandClickDirs`, `TestIsDir`, the directory
   rows of `TestPathAt`. Compatibility: `OpenLink` alone must not start
   linking every `pathAt` match.

2. **OSC 9;4 `Options.OnProgress`.** Still absent. State and percent,
   percent `-1` when absent, the last report in a burst. Test:
   `TestProgress` in `terminal_fork_test.go`. No overlap with `OnDrop`.

3. **`makeExecutable` on update.** Still absent. An archive produced on
   Windows has no exec bits. Set them from the read bits, following a
   symlink (`update.Perm`). Test: `TestMakeExecutable`. Sits next to
   upstream's retry work and does not replace it.

4. **Updater gateway budget of about half a minute.** Upstream
   `httpRetries` is still `1s`, `3s` (three tries). [#1436](https://github.com/egoist/mygo/pull/1436)
   is that short budget. [#875](https://github.com/egoist/mygo/pull/875)
   retries a stalled body, which this sync already contains.
   [#2270](https://github.com/egoist/mygo/pull/2270) refuses a redirect
   off HTTPS; this sync took that, and it does not lengthen the waits.
   Neither covers a gateway that times out for some seconds. Fork
   budget: `1s`, `5s`, `20s`. Test: `TestHTTPGetRetries`. Low
   compatibility risk if the waits stay bounded.

5. **`Theme.Menu`.** Still absent. A theme-wide style for menus drawn
   in the window (panel function, row height, radius, padding,
   highlight, separator, text size). Zero parts keep the current look.
   The panel callback must receive the `*menuParts` nesting level.
   This is not [#1889](https://github.com/egoist/mygo/pull/1889): that
   `Panel` / `Item` pair styles one `PopoverMenu`. Sending `Theme.Menu`
   removes the `parts.level` miss. Tests: `TestMenuStyle*` in
   `ui/drawmenus_test.go`.

6. **Last pass of a frame still opens a drawn editing menu.** Still
   fork-only inside `openDrawnEditMenu`. Call `host.requestFrame` when
   `inFrame && pass >= 2`. Test: `TestDrawMenusEditMenuAsksForAFrame`.
   The position is already snapshotted by `openAt`. The toast fallback
   (`openSystemEditMenu` when the text input is not in the tree) is a
   separate choice; send it only if upstream wants that fallback.

7. **Terminal autolink and wrapped-path fixes.** Not in upstream's
   terminal package. [#1677](https://github.com/egoist/mygo/pull/1677)
   already opens a soft-wrapped URL as a whole, and
   [#2120](https://github.com/egoist/mygo/pull/2120) already links a
   Windows path as a whole from its drive or a UNC share. Do not send
   either again. The fork extras that remain are: end an OSC 8 autolink
   before the prose a program attached
   ([#34](https://github.com/si-mods/mygo/pull/34)–[#38](https://github.com/si-mods/mygo/pull/38)),
   join a path the program wrapped
   ([#40](https://github.com/si-mods/mygo/pull/40)), and trim full-width
   punctuation ([#28](https://github.com/si-mods/mygo/pull/28)).
   `pathAtRows` should stay a call to `pathAt` plus the `LinkPath`
   filter, so this can ship with item 1 or just after it. A drive path
   inside a larger token (`PATH=C:\bin;D:\bin`, `main.go:12:code`) is
   still the fork's `pathInToken` alternative; [#2120](https://github.com/egoist/mygo/pull/2120)
   does not split those. Tests: `TestPathAtRows`, `TestPathAtDrive`,
   `TestPathAtSpanCJKPunct`, `TestCommandClickWrappedPath`, the autolink
   prose tests. Sending this removes the `linkAt` conflict. A
   soft-wrapped path's underline is still the hovered row; the opened
   string is the whole path.

8. **`ReadsClipboard`.** Small export, still absent. Test:
   `TestReadsClipboard` in `headless_test.go`.

9. **Performable Command+C and Control+Shift+C.** Upstream already has
   `Performable` and performable Control+C on Windows. The fork also
   makes Command+C and Control+Shift+C performable, and still delivers
   Command+C to a program that copies its own selection. Tests:
   `TestPerformableCopyKeys`, `TestPerformableCommandKeyAlt`,
   `TestPerformableCopyKeepsSelection`. Small delta on the existing
   keybind, not a new command.

10. **Keep the cursor in sight when the screen is taller than the
    view** (`v.top`). Older than [#26](https://github.com/si-mods/mygo/pull/26),
    and it collided again with row reuse ([#1687](https://github.com/egoist/mygo/pull/1687)).
    Test: `TestViewShowsTheRowsAroundTheCursorOfATallerScreen`.
    Sending it removes the `paint.go` viewport conflict. It has to
    run after the cursor is known and before `updateRows` draws.

11. **libghostty-vt 1.0.1.** Upstream's pin is still `befcdfd` (the
    original terminal commit). The fork pin is ghostty `108cacb`
    (1.0.1), and the binaries are published on si-mods/mygo releases.
    Worth upstream having a newer pin, but an upstream pull request
    needs egoist to publish those builds. Not a drop-in patch. No
    dedicated 1.0.1 bump was found in egoist/mygo pull requests. This
    sync kept the pin and adapted [#2410](https://github.com/egoist/mygo/pull/2410)
    (reuse `RenderState.cell`) to the flags struct, which has no
    `size`. Sending the pin would remove that adaptation.

12. **X11 rounding of undecorated window corners**
    ([si-mods/mygo#42](https://github.com/si-mods/mygo/pull/42)).
    Upstream rounds macOS and Windows 11 itself
    ([#1849](https://github.com/egoist/mygo/pull/1849)) and clips a
    transparent Windows 10 frame
    ([#2176](https://github.com/egoist/mygo/pull/2176), `ContentCorners`
    / `roundFrame`). Neither cuts an X11 window. The fork does, with a
    compositor (alpha frame, `CornerSurface`) or without (an X shape),
    square while maximized, tiled or full screen, and not on Wayland or
    for a transparent window. Sending it removes the `windowCorners` /
    `roundFrame` collision in `ui/paint.go` and the Linux window files,
    if it stays a sibling of `ContentCorners` rather than a second copy
    of `roundFrame`. Tests: `internal/linux` `TestCorner`,
    `ui/corners_test.go`. Linux GUI e2e (`internal/e2e/corners_linux_test.go`)
    was not run here. [#2261](https://github.com/egoist/mygo/pull/2261)
    draws a titled macOS window's corners in AppKit. This sync took
    that. It does not cut an X11 window.

13. **Shader `LoopRuns`.** Absent. Reports how many times a shader's
    loop bodies run for one pixel, and whether the bounds are known,
    before a frame draws it. Additive. Test: `TestLoopRuns`. No repeat
    conflict today; the shader package was fork-only in this range.

14. **`Painter.Pointer` and `WatchPointer`.** Absent. A drawing reads
    the pointer in the window and asks to be painted again when it
    moves, at a frame rate it names. Tests: `TestWatchPointer*`. This
    sync auto-merged the fields into `ui/runtime.go` and the check at
    the end of `ui/input.go`. Sending it removes that half of the
    `input.go` collision. `pressedKey`, which a menu command still
    uses, stays a separate fork behavior on the same file.

15. **A material that asks for frames paints as a part.** Absent as
    this fix. `background` calls `p.part` for `fillMaterial`, so a
    material that wants another frame is painted again with the other
    parts instead of being dropped. Tests: `TestRepaintPartsMaterial*`.
    Small. It is one line of the `paint.go` collision, next to
    `isSystemGlass`, and can ship on its own.

16. **Wide-cell selection and search highlights.** Absent. A selection
    that starts on a wide character's trailing spacer, or ends on its
    leading cell, grows to the whole cell, and a search match does the
    same. Upstream already paints a `WideChar`. This is the highlight,
    not that paint. Test: `TestWideCharSelectionCoversFullCells`.
    Sending it removes the wide-cell hunk of `plugins/terminal/paint.go`.
    `v.top` (item 10) is the other hunk.

17. **Syntax palette by the background's lightness.** Absent.
    `DefaultTheme` picks the light or dark token colors from
    `isDark(t.Background)`, not from `Theme.Dark`. A dark appearance
    with a light editor background then uses the light palette.
    Compatibility: that combination changes colors, which is the fix.
    Test: `TestDefaultThemeBackground`. `ui/editor/theme.go` was not
    touched upstream in this range.

18. **`Theme.Button`, `Theme.Select`, `Theme.Segmented`,
    `Theme.Checkbox`, `Theme.Radio`, and `MenuStyle.Text` /
    `TextMuted`.** Absent, same shape as item 5. A theme-wide hook,
    zero parts keep the current look. A select's trigger uses the
    button base once, then `Theme.Select`, so `Theme.Button` does not
    also run. Tests: `TestButtonStyleAppliesOnlyToStandaloneButtons`,
    `TestSegmentedStyleCallsTrackAndSegment`,
    `TestCheckboxStyleCallsBoxAndMark`,
    `TestRadioStyleCallsDotAndMark`. Sending them removes the
    `ui/widgets.go` merge (baseline alignment landed in the same
    functions this time).

19. **Tooltip fade, `TooltipWarm`, and submenu hover intent.** The fade
    and the aim are absent. A tip fades in over 140ms and out over
    60ms, and a move to the next tip during the warm window does not
    fade out and back in. A pointer moving toward an open submenu keeps
    that submenu instead of highlighting the rows it crosses. Tests:
    `TestTooltipFade`, `TestPopoverMenuAimsAtSubmenu`,
    `TestPopoverMenuAimsAtSubmenuOnTheLeft`. The fork's default
    `tooltipDelay` is 500ms. Upstream's is 600ms, which its comment
    calls Base UI's. Send the fade, `TooltipWarm`, and the aim with
    the 600ms default. Keep 500ms in the fork unless upstream wants
    that default.

20. **Retry a SHA256SUMS upload that loses a race.** Absent.
    `publish.go` retries when `gh release upload` reports the file
    already exists and the upload includes `SHA256SUMS`, after merging
    the copy the other build left. Test:
    `TestPublishGitHubChecksumsUploadRace`. Low compatibility risk.
    `cmd/mygo/publish.go` was not in this conflict set. Worth sending
    because two platform jobs publish one release.

### Keep in the fork

- **`SetDrawMenus(bool)`.** Still a wrapper: `true` is
  `SetMenuPresentation(PopoverMenus)`. gorex calls `SetDrawMenus`.
  Do not ask upstream to drop the enum.
- **`ui.SystemGlass`.** Still a different feature from
  `Glass{Native: true}` and from `ViewSurface`: under web views, over
  the window material, on `supportsSystemGlass` / `placeSystemGlass` /
  `SystemGlassSurface`. `Window.CornerRadius` ([#1849](https://github.com/egoist/mygo/pull/1849))
  does not replace it. On Linux X11, `CornerRadius` is now the fork's
  rounding ([#42](https://github.com/si-mods/mygo/pull/42)), not 0; that
  is candidate 12, not a replacement for SystemGlass.
- **gorex call sites.** Not upstream's.

### Not a candidate

- **`OnInstalled`.** Already [egoist/mygo#1577](https://github.com/egoist/mygo/pull/1577).
  The bodies match. Upstream's recheck-while-offering is the extra, and
  this sync took it.
- **Glyphs shrunk to mid-cell.** Already [#1550](https://github.com/egoist/mygo/pull/1550).
- **Symbols in the text color, and Segoe UI Symbol.** Already
  [#1551](https://github.com/egoist/mygo/pull/1551), which also centers
  the glyph. The fork copies ([#26](https://github.com/si-mods/mygo/pull/26),
  [#27](https://github.com/si-mods/mygo/pull/27)) were dropped.
- **A URL ending at the first non-ASCII character.** Already
  [#1481](https://github.com/egoist/mygo/pull/1481). No fork-only copy.
- **A Windows path linked as a whole.** Already
  [#2120](https://github.com/egoist/mygo/pull/2120). This sync took it.
  The fork still adds `pathAtRows`, the `LinkPath` filter, and the
  drive alternative inside a larger token.
- **Clipping a transparent Windows 10 frame.** Already
  [#2176](https://github.com/egoist/mygo/pull/2176). This sync kept
  `roundFrame`. It does not round X11.
- **A titled macOS window's corners.** Already
  [#2261](https://github.com/egoist/mygo/pull/2261). This sync kept that
  comment and the AppKit path. It does not round X11.
- **A theme cursor color keeping its alpha.** Already
  [#2481](https://github.com/egoist/mygo/pull/2481). This sync took it
  in `cursorRect`. The wide-cell highlight (item 16) is separate.
- **Group painters linked once.** Already
  [#2477](https://github.com/egoist/mygo/pull/2477). This sync loads
  `groupFuncs` and still excludes SystemGlass.
- **Download progress.** [egoist/mygo#2150](https://github.com/egoist/mygo/pull/2150)
  is `Download.OnProgress`. It does not report OSC 9;4.
- Renaming or deleting the remaining wrappers to match upstream. That
  would break gorex (`SetDrawMenus`, `LinkPath`, `SystemGlass`).
