# claude-here — Plan v3 (after Codex + Fable review; owner decisions applied)

Unofficial Windows Explorer integration for Claude Code. Right-click a folder, the empty space in a
folder, or a drive → pick a Claude Code action → a terminal opens directly into Claude.

## 1. Outcome

| # | Menu item                 | Runs              | Folder | Background | Drive | Default on first install |
|---|---------------------------|-------------------|:------:|:----------:|:-----:|:------------------------:|
| 1 | Open with Claude Code     | `claude`            |   ✓    |     ✓      |   ✓   | Y                        |
| 2 | Resume with Claude Code   | `claude --resume`   |   ✓    |     ✓      |   ✓   | Y                        |
| 3 | Continue with Claude Code | `claude --continue` |   ✓    |     ✓      |   ✓   | Y                        |
| 4 | Init with Claude Code     | `claude "/init"`    |   ✓    |     ✓      |   ✗   | Y (owner decision)       |

- Init is never registered on drives (a misclick would run an agentic /init across a whole drive).
- Icon: setup asks: (a) Claude icon read from the user's installed, Anthropic-signed `claude.exe`
  (default), or (b) neutral icon of our own. The repo never contains Anthropic's logo — not in code,
  README screenshots, or the GitHub social preview.

### Unavoidable "steps" (owner sign-off needed)
- Win11: classic verbs sit under "Show more options" / Shift+right-click. Top-level needs a signed
  sparse package (v2, needs a code-signing cert).
- Claude itself shows a workspace-trust prompt the first time in a folder, and login on first run.
  Not bypassed — those are security features.

## 2. Architecture

Single Go binary `claude-here.exe` (console subsystem, amd64). Deps: Go stdlib + `golang.org/x/sys/windows` only.
Go version pinned. Built with `-trimpath`.

Commands:
- no args (double-click) → `setup`; pauses before exit when it owns its console (else the window vanishes).
- `setup` — asks per item `[Y/n]` / `[y/N]`; prompt default = current state if installed, else the
  first-install default above. Icon choice. Collect all answers first, then apply, then verify.
  Flags for scripting: `--open=on|off --resume=on|off --continue=on|off --init=on|off --icon=claude|neutral`;
  unspecified flags preserve current state; EOF on stdin aborts with no changes.
- `launch <open|resume|init> <dir>` — what Explorer invokes.
- `status` — shows every owned key, flags partial/malformed state, claude path, icon source.
- `uninstall` — removes every owned key + the Apps & features entry; install dir is deleted by a
  detached cleanup step after the process exits.

### Install / upgrade lifecycle
- Install dir: `%LOCALAPPDATA%\Programs\claude-here\claude-here.exe`.
- If running from the install path → skip copy. Otherwise stage `claude-here.exe.new`, verify, rename
  the old exe to `.old` (works even while running), move new into place, then update the registry; on
  failure the old install keeps working. `.old` cleaned on next run.
- Copy by bytes, so the Mark-of-the-Web stream does not follow into the installed copy.
- Apps & features entry (`HKCU\...\Uninstall\claude-here`) with **Modify** → `setup` and **Uninstall** →
  `uninstall`, so "change which menus I have" is discoverable without hunting in AppData.

### Registry (HKCU only — no HKLM, ever)
Exact owned key list (11 verbs), nothing matched by prefix:
`HKCU\Software\Classes\{Directory, Directory\Background, Drive}\shell\ClaudeHere.{1Open,2Resume,3Continue,4Init}`
(minus Drive\…4Init). The numeric prefix sets the order, if Explorer sorts verbs by key name (to verify).
- `MUIVerb` (REG_SZ) = label. `Icon` (REG_SZ) = `C:\Users\<u>\.local\bin\claude.exe,0` (unquoted), or
  the path to our own exe for the neutral icon.
- `MultiSelectModel` = `Single` on Folder/Drive verbs, so a multi-select can't spawn N windows.
- `command` (REG_SZ):
  - Folder / Drive: `"<install>\claude-here.exe" launch open "%1\."`
  - Background: `"<install>\claude-here.exe" launch open "%V\."`
  The `\.` suffix stops `"D:\"` from being parsed as `D:"` (escaped quote). The launcher cleans the path
  and checks that it exists and is a directory.

### Launch flow (security-critical)
1. **Resolve claude to an absolute path BEFORE touching the clicked folder.** Order: the path recorded
   at setup → `%USERPROFILE%\.local\bin\claude.exe`. The clicked folder is never searched; relative
   PATH entries are rejected; Go's `exec.ErrDot` protection is never suppressed. **Native `claude.exe`
   only — no `.cmd`/npm/`cmd /c` path** (that route searches the current directory and would let a
   planted `node.exe`/`claude.cmd` in a cloned repo run on right-click).
2. Child env: inherited env + `NoDefaultCurrentDirectoryInExePath=1`.
3. Start claude with `Cmd.Dir = <folder>` (set as a process attribute; the folder never appears in any
   command line or shell string). Stdin/Stdout/Stderr wired explicitly to the console (Go defaults them
   to NUL otherwise). Same console, so the window that opens IS Claude.
4. Ctrl+C / Ctrl+Break: the parent swallows them with `signal.Notify` + drain (per-process). NOT
   `SetConsoleCtrlHandler(NULL,TRUE)` / `signal.Ignore`, whose ignore flag is inherited by the child and
   would make Claude uninterruptible.
5. Exit: the launcher **always exits 0** (Windows Terminal's default `closeOnExit` otherwise leaves
   dead "[process exited with code N]" tabs).
   - Launcher-level failures (folder missing, claude not found, start failure) → always shown with
     `Press any key to close`.
   - Child non-zero exit → pause with message, unless the console is closing. Exact codes for
     "user cancelled the picker" vs real errors are measured in milestone 0 and excluded.
   - No wrapper-side "no sessions — start new chat?" logic. Empty-history behaviour of `--resume` is
     Claude's (known upstream bugs: it can print "No conversations found" and exit, or hang).
6. No console-title setting, no PATH refresh (claude sets its own title; stale env is standard for
   anything launched from Explorer — documented).

## 3. Distribution & trust
- GitHub Releases: `claude-here-windows-amd64.exe` + `.zip` + `SHA256SUMS` + build-provenance attestation.
  README shows how to verify (`Get-FileHash`, `gh attestation verify`).
- README states accurately: unsigned → SmartScreen may warn; **Smart App Control blocks unsigned
  apps outright** (no click-through); Defender may false-positive (we'll submit to Microsoft if so).
  Code signing (e.g. Azure Artifact Signing) is a later improvement and the route to the Win11 top-level menu.
- winget manifest: later.

## 4. Repo & GitHub (`dev-fJ-del/claude-here`, public)
Access model: personal public repo, no collaborators → outsiders can open issues and fork+PR; only the
owner can merge. (Also confirm: no write deploy keys, no GitHub Apps with write access.)
- Features: Issues ON; Wiki, Projects, Discussions OFF. Squash-merge only; auto-delete head branches.
- Ruleset A `main` (no bypass): block force-push, block deletion.
- Ruleset B `main` (owner bypass): require PR + passing CI, **0 required approvals** (a sole owner can't
  approve their own PR).
- Ruleset C tags `v*`: only the owner can create; update/delete blocked.
- Security: private vulnerability reporting ON (SECURITY.md points to it); secret scanning + push
  protection ON; immutable releases ON; Dependabot (gomod, github-actions). Owner: ensure 2FA is on.
- Actions: approval required for all outside contributors; default `GITHUB_TOKEN` read-only; Actions
  can't create/approve PRs; all actions pinned to commit SHA; **no `pull_request_target` / `workflow_run`**.
  - `ci.yml` on `pull_request` + `push`: windows-latest, read-only, no secrets: vet, test, build.
  - `release.yml` on `v*` tag: fails unless the tagged commit is in `main`'s history and tests pass;
    job-scoped `contents: write`, `id-token: write`, `attestations: write`.
- Files: README (with disclaimer: "Unofficial; not affiliated with or endorsed by Anthropic. Claude is a
  trademark of Anthropic, PBC."), LICENSE (MIT — owner to confirm), CODEOWNERS (auto-requests owner
  review; not an enforcement mechanism), issue templates, SECURITY.md, CONTRIBUTING.md.

## 5. Testing
- Unit: path normalisation (`D:\.`, `\\srv\share\.`, spaces, `& % ; ! ^ ( )`, unicode), claude
  resolution never touches cwd (planted `claude.exe`/`node.exe` in target dir is ignored), registry
  apply/verify/remove against a scratch key, setup answer/flag/EOF handling.
- Manual acceptance on this machine (recorded with Windows / Terminal / Claude versions):
  each verb × each location; drive root; UNC share root; multi-select; Windows Terminal as default vs
  conhost; Ctrl+C inside Claude; closing the window mid-session; cancelled resume picker; failure
  pause; setup re-run while a Claude window is open; upgrade; uninstall leaves zero keys and no files.

## 6. Milestones
0. **Verify on this machine before coding** (throwaway test key, removed after):
   a) HKCU verbs show up on build 26300 (if not → stop and redesign; no HKLM fallback);
   b) a console exe launched from Explorer opens in Windows Terminal ("Let Windows decide" setting);
   c) `claude --resume` / `claude --continue` in a folder with no sessions; exit codes for normal quit / cancelled picker;
   d) `claude "/init"` runs /init as the initial prompt;
   e) verb ordering by key name; icon-load latency from the ~400 MB claude.exe (if slow → extract a
      local `.ico` into the install dir at setup).
1. Install Go (`winget install GoLang.Go`); create `D:\repos\claude-here` + GitHub repo + settings (§4).
2. Implement + tests.
3. Code review: Codex + Fable, independently.
4. Tag v0.1.0 → release.

## Cut from v1 (by review)
HKLM fallback · npm/`.cmd` support · PATH refresh · console title · arm64 build · wrapper-side
"start new chat?" prompt · Start Menu shortcut (Apps & features entry covers "change later").
