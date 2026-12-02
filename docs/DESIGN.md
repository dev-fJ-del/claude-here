# claude-here: design (as built, v0.1)

Unofficial Windows Explorer integration for Claude Code. Right-click a folder, the empty space in a
folder, or a drive → pick a Claude Code action → a terminal opens directly into Claude.

The plan was reviewed independently by Codex and Fable before any code was written; the code was then
reviewed by both, fixed, and re-reviewed by both. Decisions below note where a review changed the design.

## 1. Menu items

| # | Menu item                 | Runs                | Folder | Background | Drive | Default on first install |
|---|---------------------------|---------------------|:------:|:----------:|:-----:|:------------------------:|
| 1 | Open with Claude Code     | `claude`            |   ✓    |     ✓      |   ✓   | on |
| 2 | Resume with Claude Code   | `claude --resume`   |   ✓    |     ✓      |   ✓   | on |
| 3 | Continue with Claude Code | `claude --continue` |   ✓    |     ✓      |   ✓   | on |
| 4 | Init with Claude Code     | `claude "/init"`    |   ✓    |     ✓      |   ✗   | on |

- Init is never registered on drives, and the launcher refuses to run it on a drive, mounted-volume or
  share root, also when reached through a folder that is a junction/symlink to one (a misclick would run
  an agentic `/init` over a whole drive). This guards against misclicks, not attackers: if Windows
  can't tell where a link leads, Init is not blocked.
- Icon, chosen at setup: the Claude icon read at runtime from the user's own installed, Anthropic-signed
  `claude.exe` (default), or Windows' own `cmd.exe` icon. The icon is never bundled in the program.
  The README screenshot shows the Claude icon (owner decision); if Anthropic objects, it is swapped for
  the neutral variant.
- Unavoidable steps, accepted by the owner: on Windows 11 the items are under "Show more options" /
  Shift+right-click (the top-level menu needs a signed package, see §5); Claude's own workspace-trust
  prompt and first-run login are security features and are not bypassed.

## 2. Program

Single Go binary `claude-here.exe` (console subsystem, amd64). Dependencies: the Go standard library and
`golang.org/x/sys` only. Built with `-trimpath`.

| Command | Purpose |
|---|---|
| *(no args)* | Same as `setup`; what double-clicking does. |
| `setup [flags]` | Asks Y/n per item and the icon; defaults are the current state if installed, else all on + Claude icon. A different copy run over an install asks one question instead (see Upgrade question). Then installs, writes the registry, reads it back to verify. |
| `launch <item> <folder>` | What Explorer runs. |
| `status` | Shows every owned entry and reports problems (missing exe, missing Apps entry, outdated or partly installed items, missing `claude.exe`). |
| `uninstall` | Removes every owned registry key and the installed files. |

Setup flags: `-open/-resume/-continue/-init=on|off`, `-icon=claude|neutral`, `-claude-path=…`. **Any flag
makes setup non-interactive**: omitted choices keep their current value, it never prompts or pauses, and
empty values are rejected (review: automation must not hang). With no flags, EOF on stdin aborts with
nothing changed. When the process owns its console (double-click, Settings → Apps), it pauses before exit.

### Finding claude.exe

- At setup: `-claude-path` if given (only that); else the path recorded by an earlier setup (review: a
  re-run must not forget a custom path); else `claude.exe` in an **absolute** PATH folder (relative
  entries such as `.` are skipped; PATH is enumerated directly rather than via `exec.LookPath`); else
  `%USERPROFILE%\.local\bin\claude.exe`.
- At click time: the recorded path, else the standard location. Never PATH, never the current folder.
- Only a native `.exe` is accepted. npm `claude.cmd` shims are rejected: they run through `cmd.exe`,
  which searches the current folder, so a cloned repo could plant `node.exe` or `claude.cmd` (review).

## 3. Registry (HKEY_CURRENT_USER only, never HKLM)

An exact list of 11 verb keys, nothing matched by prefix:
`HKCU\Software\Classes\{Directory, Directory\Background, Drive}\shell\ClaudeHere.{1Open,2Resume,3Continue,4Init}`
(minus `Drive\…\4Init`), plus `HKCU\Software\claude-here` (settings) and
`HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\claude-here` (Settings → Apps entry with
**Modify** → `setup` and **Uninstall** → `uninstall`, same icon as the menu).

- Explorer orders static verbs by **key name**, not label (verified), hence the numeric prefixes.
- `MUIVerb` = label; `Icon` = `C:\…\claude.exe,0` (unquoted); `MultiSelectModel=Single` on folder and
  drive verbs so a multi-select can't open N windows.
- `command`: `"<install>\claude-here.exe" launch <item> "%1\."` (folder, drive) or `"%V\."` (background).
  The `\.` stops a drive root `"D:\"` from arriving as `D:"` (the backslash would escape the quote).
  A test substitutes paths into the real command, splits it with Windows' own rules, and normalises it.
- An earlier review rejected an HKLM fallback: a machine-wide verb pointing into one user's
  `%LOCALAPPDATA%` would let that user's files run for every user.

## 4. Behaviour

### Launch (security-critical)
1. Clean and validate the folder argument (absolute, exists, is a folder; Init: not a root).
2. Resolve `claude.exe` to an absolute path (§2). This never looks inside the clicked folder.
3. Start Claude with the folder as the working directory, set as a process attribute: it never appears
   in a command line or shell string. Stdin/stdout/stderr go to the same console, so the window that
   opens *is* Claude. Child environment gets `NoDefaultCurrentDirectoryInExePath=1`.
4. Ctrl+C / Ctrl+Break are swallowed by the launcher with `signal.Notify`, not with
   `SetConsoleCtrlHandler(NULL, TRUE)` or `signal.Ignore`, whose ignore flag the child would inherit and
   which would make Claude uninterruptible (review).
5. Console input/output modes are saved before and restored after Claude exits, with mouse/focus/paste
   reporting switched off, so a crashed child can't leave the terminal sending stray keystrokes (review).
6. The launcher **always exits 0**: Windows Terminal keeps a dead tab open after a non-zero exit.
   It pauses with "Press any key to close" on its own errors and when Claude exits non-zero, except
   after Ctrl+C (`0xC000013A`) or when the window is closing. The pause waits for a real key-down event
   (mouse/focus events ignored, earlier input discarded) and treats Ctrl+C as a key.

### Verified on the owner's machine
Windows 11 26H2 (build 26300), Windows Terminal as default terminal, Claude Code 2.1.334:
per-user verbs appear; a console app started from Explorer opens in Windows Terminal; every item works
on folders, folder background and drives; Ctrl+C and closing the window behave; `--resume` with no
history shows Claude's own empty picker; `--continue` with no history exits 1 ("No conversation found to
continue"), which the launcher explains; `claude "/init"` runs `/init` as the first prompt; menu opening
with the icon read from the ~400 MB `claude.exe` is not noticeably slow.

### Install, upgrade, uninstall
- Install folder: `%LOCALAPPDATA%\Programs\claude-here`. Running from there skips the copy.
- Upgrade: copy to `claude-here.exe.new` by bytes (the Mark-of-the-Web stream does not follow, so there
  is no security prompt on every click), verify the SHA-256, rename the old exe to `.old` (Windows allows
  renaming a running exe, so an open Claude window doesn't block it), move the new one in, then update
  the registry. If replacing the exe fails, the old one is put back and keeps working. If a registry
  step fails afterwards, setup reports it and running setup again repairs it. `.old` copies are
  removed on later runs.
- Upgrade question: when setup runs without flags, claude-here is already installed and the running exe
  is not the installed copy (usually a new download), it asks one question instead of all of them.
  Any trace of an install counts: saved settings, a menu item, the Settings → Apps entry or the
  installed exe (review: a downgrade must be caught even when the settings are gone).
  The installed version is read from the installed exe's version information, or, for an exe without
  it (v0.1.0) or a missing one, from the Settings → Apps entry (`DisplayVersion`). The exe comes first
  because a setup that fails after replacing it leaves `DisplayVersion` stale (review). The versions
  are compared by number, and a release counts as newer than its own pre-releases:
  - newer: "Upgrade to vY and keep these menu items?" [Y/n]
  - same: "Repair it and keep these menu items?" [Y/n]
  - order unknown (a `dev` build, no recorded version, two different pre-releases): "Replace it with
    this copy?" [Y/n]
  - older: "Install vY anyway?" [y/N]
  Yes keeps the current items and icon. No goes on to the full questions, except for a downgrade,
  where No cancels with nothing changed (otherwise its default would not protect anything).
  Without a known saved icon there is nothing to keep (review: "keep" must not silently change the
  icon), so an upgrade goes straight to the full questions; a downgrade is still confirmed first.
  Settings → Apps → Modify runs the installed copy, so it always asks everything. Scripted setup never
  asks. Only copies from v0.2.0 on ask this; v0.1.0 run over a newer install asks every question.
- Uninstall removes the registry keys, then **only the files claude-here created** (`claude-here.exe*`).
  Anything else is left, and so is the folder. A folder that is a junction or link is refused outright
  (review: a link to someone's data must never be emptied). Files still running are moved into a
  `claude-here-removed-*` folder in `%TEMP%`, or next to the install folder if `%TEMP%` is on another
  drive, and deleted on a later run. Trash folders are matched by literal name, not a wildcard. An
  earlier design used a delayed `cmd.exe /c rd /s /q`; review showed it could fail behind the pause
  prompt or delete a quick reinstall, so it was removed.

## 5. Distribution and trust

- Releases are built by `.github/workflows/release.yml` on a `v*` tag, in two jobs:
  - `build` (read-only token): refuses a tag whose commit is not on `main` (only the owner can create
    tags, so this catches owner mistakes, not attackers), runs vet and the tests, and builds
    `claude-here-<tag>-windows-amd64.exe`, a `.zip` and `SHA256SUMS.txt`.
  - `publish` (the only job with write, OIDC and attestation rights; runs no project code): signs a
    GitHub build-provenance attestation and creates the release as a draft with all files attached,
    then publishes it. Releases are immutable once published. A draft left by an earlier failed run
    is deleted first, so a re-run works.
- Release builds embed Windows version information:
  - Product name `claude-here`, the version from the tag, copyright, and an "unofficial" comment.
  - It's written by `tools/genversion`, which uses `internal/winres`: a small writer for the
    resource object (`.syso`) that `go build` links in, with no extra dependencies.
  - Both workflows read the details back from the built exe and fail if they are wrong.
  - A test links the object into a real program and reads it back through the Windows API.
- The exe is unsigned: SmartScreen may warn; Smart App Control blocks unsigned apps outright. Plan:
  apply to the SignPath Foundation (free code signing for open source) after v0.1.0. SignPath
  requires the product name and version in the exe, hence the version information above.
- v2: a Microsoft Store MSIX build. The Store signs packages for free, and a packaged
  `IExplorerCommand` handler (C++) can appear in the Windows 11 top-level menu. That needs its own
  branding, and Claude must be launched outside the package container.

## 6. Repository (`dev-fJ-del/claude-here`, public)

- Only the owner can push or merge; anyone can open issues or fork and open PRs. No collaborators,
  no deploy keys.
- Rulesets: `main` can't be force-pushed or deleted (no bypass); changes to `main` need a PR with the
  `test` check passing and 0 approvals (a sole owner can't approve their own PR; owner may bypass);
  only the owner can create `v*` tags, and tags can't be moved or deleted.
- Private vulnerability reporting, secret scanning with push protection, Dependabot alerts and
  updates, immutable releases.
- Actions: GitHub-owned actions only, pinned to commit SHAs; default token read-only; Actions can't
  approve PRs; workflow runs from outside contributors need approval; no `pull_request_target` or
  `workflow_run`.

## 7. Cut from v1
HKLM fallback · npm/`.cmd` support · PATH refresh at click time · console title · arm64 build ·
wrapper-side "start a new chat?" prompt · Start Menu shortcut (the Settings → Apps entry covers "change later").
