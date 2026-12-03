# Security Policy

## Supported Versions

| Version | Supported |
| ------- | --------- |
| 1.0.x   | Yes       |

## Security Architecture & Safety Model

Because **Saken Uninstaller** modifies files, Registry keys, Windows services, scheduled tasks, and NTFS junctions, safety boundaries are enforced directly in the Go backend:

- **Non-destructive defaults:** Files are routed to the Windows Recycle Bin by default, and `.reg` rollback backups are exported before Registry cleanup.
- **Protected system & user boundaries:** Critical Windows folders (`Windows`, `System32`, `WinSxS`, root drives), sensitive user credential directories (`.ssh`, `.gnupg`, `.aws`, `.kube`, `.azure`), critical Registry ancestors/`WOW6432Node`, kernel drivers, shared game launchers, and Windows core Appx/tasks are blocked from removal.
- **Anti-traversal & symlink/reparse safety:** Filesystem and leftover operations reject UNC network paths, inspect `Lstat`/reparse ancestors before traversal or removal, and harden COM STA Recycle Bin calls.
- **Standard-user first:** Runs `asInvoker` with zero background services; privileged actions prompt explicitly for UAC elevation only when needed.
- **Zero telemetry:** Saken Uninstaller does not collect analytics or phone home. The only outbound network request is the manual **Check for Updates** action querying `https://api.github.com/repos/ImSyrp/Saken-Uninstaller/releases/latest`.
- **Strict production CSP:** Built bundles enforce a strict `Content-Security-Policy` restricting script execution to local bundled Wails/app origins.

## Reporting a Vulnerability

Please **do not open a public GitHub issue** for security vulnerabilities (especially anything involving UAC elevation boundaries, symlink/junction escapes, unsafe deletion, or command injection).

Instead, report privately via **GitHub Security Advisories**:

- https://github.com/ImSyrp/Saken-Uninstaller/security/advisories/new

Please include:
1. Saken Uninstaller version, architecture (`amd64` / `arm64`), and Windows build.
2. Exact steps or minimal reproduction test case.
3. Expected boundary vs. observed behavior.

We will acknowledge reports within 72 hours and coordinate a fix before public disclosure.
