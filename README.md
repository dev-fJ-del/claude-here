# claude-here

Right-click any folder in Windows Explorer and jump straight into [Claude Code](https://code.claude.com/docs).

<p align="center"><img src="docs/menu.png" alt="Explorer right-click menu showing Open, Resume, Continue and Init with Claude Code" width="277"></p>

| Menu item                 | Runs                | You land in                               |
|---------------------------|---------------------|-------------------------------------------|
| Open with Claude Code     | `claude`            | a new chat in that folder                 |
| Resume with Claude Code   | `claude --resume`   | the picker of earlier chats in that folder |
| Continue with Claude Code | `claude --continue` | your most recent chat in that folder      |
| Init with Claude Code     | `claude "/init"`    | Claude writing a `CLAUDE.md` for the project |

The items appear when you right-click a folder, the empty space inside a folder, or a drive.
Init is not offered on drives, and refuses to start on a drive or network-share root (also through a
folder that links to one) as a guard against misclicks. Choose which items you want during setup, and
change them any time.

## Requirements

- Windows 10 or 11
- Claude Code, native install (`claude.exe`). See the [official setup guide](https://code.claude.com/docs/en/setup).

## Install

1. Download `claude-here-<version>-windows-amd64.exe` from the [latest release](https://github.com/dev-fJ-del/claude-here/releases/latest).
2. Double-click it and answer the questions (press Enter to accept each default):

   ```text
   Which menu items do you want? Press Enter to keep the default (capital letter).
     Open with Claude Code      (claude)             [Y/n]:
     Resume with Claude Code    (claude --resume)    [Y/n]:
     Continue with Claude Code  (claude --continue)  [Y/n]:
     Init with Claude Code      (claude "/init")     [Y/n]:

   Menu icon:
     1) Claude icon (read from your installed claude.exe)
     2) Neutral icon
   ```

3. Right-click a folder. **On Windows 11, the items are under "Show more options"** (or hold Shift while right-clicking).

Setup copies itself to `%LOCALAPPDATA%\Programs\claude-here` and only writes under `HKEY_CURRENT_USER`,
so it never needs admin rights. You can delete the downloaded file afterwards.

> **"Windows protected your PC"?** The exe is not code-signed yet, so SmartScreen may warn on first run:
> click **More info → Run anyway**. If **Smart App Control** is on, Windows blocks unsigned apps with no way
> to continue, and that includes a copy you build yourself. Signed releases are planned; see the
> [code signing policy](#code-signing-policy).

## Update

Download the new release and run it, as when installing. Setup sees that claude-here is installed and asks
one question:

```text
claude-here v0.1.0 is installed.
Your menu items: Open, Resume, Continue, Init (Claude icon)
Upgrade to v0.2.0 and keep these menu items (n to choose again)? [Y/n]:
```

Press Enter to upgrade and keep your menu items and icon, or answer `n` to choose them again. From v0.2.0
on, running an older version than the installed one warns you and defaults to No (v0.1.0 doesn't check).
claude-here doesn't check for updates itself. To hear about new releases, watch the repository:
**Watch → Custom → Releases**.

## Change or remove

- **Settings → Apps → Installed apps → claude-here → ⋯ → Modify** re-runs setup with your current choices as defaults.
- **⋯ → Uninstall** removes every menu item, the settings and the installed copy.
- Or from PowerShell (setup does not add claude-here to `PATH`, so use the full path):

  ```powershell
  $ch = "$env:LOCALAPPDATA\Programs\claude-here\claude-here.exe"
  & $ch status      # show what is installed and report problems
  & $ch setup       # change your choices, or repair
  & $ch uninstall
  ```

Scripting: `& $ch setup -open=on -resume=on -continue=off -init=on -icon=claude`.
Any flag makes setup non-interactive; choices you leave out keep their current value.

## Verify the download

Each release lists SHA-256 checksums and has a build-provenance attestation proving it was built by this
repository's release workflow from the tagged commit:

```powershell
Get-FileHash .\claude-here-v0.1.0-windows-amd64.exe -Algorithm SHA256   # compare with SHA256SUMS.txt
gh attestation verify .\claude-here-v0.1.0-windows-amd64.exe --repo dev-fJ-del/claude-here `
  --signer-workflow dev-fJ-del/claude-here/.github/workflows/release.yml --source-ref refs/tags/v0.1.0
```

## Build from source

```powershell
go run ./tools/genversion -version v0.0.0-dev   # optional: name and version under Properties > Details
go build -trimpath -o claude-here.exe .
.\claude-here.exe setup
```

Requires Go (version in `go.mod`). The only dependency is `golang.org/x/sys`. The `genversion` step writes
`rsrc_windows_amd64.syso`, and every later build in that folder embeds it until you delete it or run
`genversion` again.

## How it works

Explorer runs `claude-here.exe launch <item> "<folder>"`, which opens in your default terminal. claude-here
starts your installed `claude.exe` in that folder on the same console, so the window you see *is* Claude.
If Claude exits with an error, the window stays open so you can read it.

Security, briefly:

- `claude.exe` is always run by its absolute path: the one recorded at setup, or the standard install
  location. Nothing is ever looked up in the folder you clicked, so a cloned repo can't plant a program.
- The folder is given to Claude only as its working directory, never as part of Claude's command line
  or a shell string.
- Per-user registry entries only; `claude-here status` checks them and `setup` repairs them.

The full design, including what was changed after review, is in [docs/DESIGN.md](docs/DESIGN.md).

## Security

Please report vulnerabilities privately. See [SECURITY.md](SECURITY.md).

## Code signing policy

Windows releases are being set up for free code signing through the
[SignPath Foundation](https://signpath.org) program for open-source projects, with signing by
[SignPath.io](https://about.signpath.io). Until that is in place, releases are unsigned; use
[Verify the download](#verify-the-download) to check them.

- Committers and reviewers: [dev-fJ-del](https://github.com/dev-fJ-del)
- Approvers: [dev-fJ-del](https://github.com/dev-fJ-del)

Only release builds produced by this repository's release workflow from a tag on `main` will be signed,
and each signing request is approved manually by an approver. Contributions from anyone else arrive as
pull requests and are reviewed before merging.

### Privacy policy

This program will not transfer any information to other networked systems unless specifically
requested by the user or the person installing or operating it. claude-here itself makes no network
connections; it starts Claude Code, which is separate software by Anthropic and communicates under
Anthropic's own terms and privacy policy.

## Disclaimer

This is an unofficial community project. It is not affiliated with, endorsed by, or sponsored by
Anthropic. "Claude" and "Claude Code" are trademarks of Anthropic, PBC. If you choose the Claude icon
during setup, it is read from your own installed `claude.exe`.

## License

[MIT](LICENSE)
