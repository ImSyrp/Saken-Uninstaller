<div align="center">
  <img src="build/saken-logo.svg" alt="Saken Uninstaller Logo" width="96" height="96" />
  <h1>Saken Uninstaller</h1>
  <p>
    <strong>Fast, lightweight, 100% portable Windows uninstaller &amp; deep system cleaner.</strong><br/>
    Built with Go (Wails v2), Vue 3, TypeScript, and Tailwind CSS — zero background bloat, zero telemetry.
  </p>
  <p>
    <a href="https://github.com/ImSyrp/Saken-Uninstaller/releases/latest"><img src="https://img.shields.io/github/v/release/ImSyrp/Saken-Uninstaller?label=Download&color=10b981" alt="Latest Release" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-10b981.svg" alt="MIT License" /></a>
    <img src="https://img.shields.io/badge/Platform-Windows%2010%20%2F%2011%20(amd64%20%7C%20arm64)-18181b.svg" alt="Windows 10/11 amd64 and arm64" />
    <img src="https://img.shields.io/badge/Telemetry-Zero-059669.svg" alt="Zero Telemetry" />
    <a href="https://ko-fi.com/imsyrp"><img src="https://img.shields.io/badge/Support%20on-Ko--fi-FF5E5B?logo=ko-fi&logoColor=white" alt="Support on Ko-fi" /></a>
  </p>
</div>

---

## Download (Portable Windows)

Download the latest ready-to-run build directly from **[Latest Release](https://github.com/ImSyrp/Saken-Uninstaller/releases/latest)**:

1. Under **Assets**, download `SakenUninstaller-v*-windows-amd64.zip` (standard 64-bit Windows) or `SakenUninstaller-v*-windows-arm64.zip` (Windows ARM64) — do **not** use the green `<> Code` button, which only downloads source code.
2. Extract the ZIP to any folder (100% portable, no installer required).
3. Run `saken.exe` (see [Windows SmartScreen & SHA-256 Verification](#windows-smartscreen--sha-256-verification) on first launch).

---

## Key Capabilities

- **Desktop Uninstaller & Deep Leftover Scanner:** Fast Win32 (`HKLM`/`HKCU`) inventory, orphan detection, quiet & concurrent batch uninstallation, HTML/JSON inventory export, `.sakenlist` presets, and filesystem + Registry + service + scheduled-task leftover cleanup.
- **Safety-First Rollback:** Routes removed files to the Windows **Recycle Bin** by default, exports `.reg` rollback backups before Registry edits, supports optional System Restore Points, and enforces protected path, Registry ancestor, driver, and NTFS reparse-point guardrails.
- **App Mover (NTFS Junctions):** Relocate large programs/games across local NTFS drives safely with anticheat & self-protection checks and reversible restoration.
- **Install Monitor (`saken.traces.json`):** Capture lightweight Before/After snapshots around installers to revert every newly added folder, shortcut, and Registry entry later.
- **Target Lock / Hunter Mode:** Native Win32 crosshair reticle for targeting open windows, `.lnk`/`.url` shortcuts (including Steam, Epic, Ubisoft, and Riot launchers), or dragged executables with a shared-launcher safety guard.
- **Zero-RAM Scheduled Auto-Pilot:** Optional `SakenAutoPilot` scheduled task delegating safe temp/obsolete-installer audits or cleanup to the headless CLI with zero resident background service.
- **Windows Store Apps, Features & Updates:** Remove `Appx` packages (with leftover scanning), toggle DISM Optional Features, and inspect/uninstall KB patches.
- **Quick Clean, Obsolete Installers & Browser Cleaner:** Clean safe temp caches, stale installers, browser caches, Chrome/Edge extensions, and site notification permissions while offering one-click browser lock resolution.
- **Space Radar & Duplicate Finder:** Visual disk treemap, developer/gaming cache cleanup, orphaned folder recovery, and exact duplicate file detection.
- **Startup, Scheduled Tasks & Context Menu Manager:** Enable/disable/remove startup entries, non-system scheduled tasks, and Explorer shell context menu entries safely.
- **Multi-Language & Dual Theme:** Full localization in **English**, **Español**, **Português**, **日本語**, **Русский**, and **简体中文**, across Obsidian Dark and Porcelain Light themes.

---

## Headless CLI (`saken.exe cli`)

Scriptable automation for power users and CI/maintenance workflows:

```powershell
saken.exe cli version --json
saken.exe cli apps list --query "contoso" --json
saken.exe cli apply-list .\cleanup.sakenlist --dry-run --json
saken.exe cli windows-apps list --safe-only --json
saken.exe cli extensions list --browser edge --json
saken.exe cli move list --json
saken.exe cli tasks list --orphaned --json
saken.exe cli context-menu list --orphaned --json
saken.exe cli traces list --json
saken.exe cli autopilot status --json
```

Run `saken.exe --help` for full flags (`--leftovers`, `--dry-run`, `--concurrency`, `--timeout`, `--no-elevate`).

---

## Privacy & Zero Telemetry

Saken Uninstaller runs **100% offline and portable** without background helpers, telemetry, or analytics.

The **only** outbound network request Saken Uninstaller ever initiates is the manual **Check for Updates** button inside *Help -> About*, which performs a single HTTPS `GET` to:

```text
https://api.github.com/repos/ImSyrp/Saken-Uninstaller/releases/latest
```

Portable settings and state live cleanly next to `saken.exe` (or in `%LOCALAPPDATA%\Saken` when placed in read-only locations like `Program Files`):
`saken.config.json`, `whitelist.json`, `saken.history.json`, `saken.autopilot.json`, `saken.traces.json`, `saken.moved.json`, and `./backups/`.

---

## Windows SmartScreen & SHA-256 Verification

Portable community releases are currently **unsigned** (no paid Authenticode EV certificate), so Windows Defender SmartScreen may display *"Windows protected your PC"* on first launch.

Always download releases strictly from the official [GitHub Releases](https://github.com/ImSyrp/Saken-Uninstaller/releases) page and verify your ZIP/binary against the published `SHA256SUMS.txt` before running:

```powershell
Get-FileHash .\SakenUninstaller-v1.0.0-windows-amd64.zip -Algorithm SHA256
```

Each official GitHub Release is also built transparently via GitHub Actions with **Build Provenance Attestation**.

---

## Build From Source

### Requirements
- Windows 10 / Windows 11 (Microsoft Edge WebView2 Runtime)
- [Go](https://go.dev/) 1.26+
- [Node.js](https://nodejs.org/) 20+
- [Wails CLI v2](https://wails.io/) (`go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1`)

### Commands

```powershell
# Interactive development mode
wails dev

# Run backend static analysis & tests
go vet ./...
go test -count=1 ./...

# Run frontend tests & build
npm --prefix frontend ci
npm --prefix frontend test
npm --prefix frontend run build

# Build & package portable amd64 + arm64 releases into release/
powershell -ExecutionPolicy Bypass -File .\scripts\release.ps1
```

---

## Contributing, Security & License

- **Bug reports & features:** See [.github/ISSUE_TEMPLATE/](.github/ISSUE_TEMPLATE/) (use *About -> Copy Diagnostic Info* to attach a sanitized environment summary).
- **Contributing guide:** [CONTRIBUTING.md](CONTRIBUTING.md)
- **Security policy:** [SECURITY.md](SECURITY.md)
- **Changelog:** [CHANGELOG.md](CHANGELOG.md)
- **License:** [MIT License](LICENSE)
