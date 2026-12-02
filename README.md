# claude-here

Right-click any folder in Windows Explorer and jump straight into [Claude Code](https://code.claude.com/docs).

> **Status: in development — no release yet.** See [docs/DESIGN.md](docs/DESIGN.md) for the design.

| Menu item                 | Runs                |
|---------------------------|---------------------|
| Open with Claude Code     | `claude`            |
| Resume with Claude Code   | `claude --resume`   |
| Continue with Claude Code | `claude --continue` |
| Init with Claude Code     | `claude "/init"`    |

Available on folders, the empty space inside a folder, and drives (Init is not offered on drives).
A one-time `setup` lets you choose which items you want; run it again any time to change them.

## Requirements

- Windows 10 or 11
- Claude Code, native install (`claude.exe`) — see the [official setup guide](https://code.claude.com/docs/en/setup)

## Windows 11 note

On Windows 11 the items appear under **Show more options** (or **Shift + right-click**).
Appearing in the compact top-level menu requires a code-signed app package, which is planned for a later version.

## Security

- Per-user only: writes under `HKCU`, never needs admin rights.
- Launches only your installed `claude.exe` by absolute path; never runs programs from the folder you clicked.
- Report vulnerabilities privately: see [SECURITY.md](SECURITY.md).

## Disclaimer

This is an unofficial community project. It is not affiliated with, endorsed by, or sponsored by
Anthropic. "Claude" and "Claude Code" are trademarks of Anthropic, PBC. This repository does not
contain or distribute Anthropic's logo; if you choose the Claude icon during setup, it is read from
your own installed `claude.exe`.

## License

[MIT](LICENSE)
