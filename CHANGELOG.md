# Changelog

All notable changes to **Saken Uninstaller** are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.0.0] - 2026-12-02

### Added
- **Portable Windows Uninstaller & Leftover Engine:** Fast inventory of 32/64-bit Win32 apps (`HKLM`/`HKCU`), orphan detection, silent/batch uninstallation, `.sakenlist` preset import/export, HTML/JSON inventory export, and deep leftover scanning across filesystem, registry, Windows services, and scheduled tasks.
- **Safety & Rollback First:** Sends removed leftovers to the Windows Recycle Bin by default, writes automatic `.reg` registry rollback snapshots before cleanup, supports optional System Restore Point creation, and enforces protected system path, registry hive/key, and NTFS reparse-point/junction guardrails.
- **App Mover (NTFS Junctions):** Relocates large app directories across local NTFS drives safely with anticheat/protected-root checks and clean restore flows.
- **Install Monitor (`saken.traces.json`):** Captures fast Before/After installation snapshots so tracked apps can be cleanly reverted later.
- **Target Lock / Hunter Mode:** Native Win32 crosshair reticle for targeting open windows, desktop `.lnk`/`.url` shortcuts (including Steam, Epic, Ubisoft, and Riot launchers), or dragged binaries, with a shared-launcher safety guard.
- **Zero-RAM Scheduled Auto-Pilot (`SakenAutoPilot`):** Optional Windows Task Scheduler integration running Saken's headless CLI without any resident background daemon.
- **Windows Apps, Optional Features & Updates:** Manage Microsoft Store (`Appx`) packages with leftover detection, DISM optional features, and installed KB updates.
- **Quick Clean, Obsolete Installers & Browser Cleaner:** Cleans safe temporary files, stale setup installers, browser caches, Chrome/Edge extensions, and site notification permissions while letting users close only locked browsers cleanly.
- **Space Radar & Duplicate Finder:** Visual treemap, developer/gaming cache cleaner, orphaned folder scanner, and fast duplicate file detection.
- **Startup, Scheduled Tasks & Context Menu Manager:** Inspect and safely disable/remove startup entries, non-system scheduled tasks, and Explorer context menu shell items.
- **Diagnostics & System Health Score:** One-click health overview, Activity & `.reg` Backup Manager, portable profile export/import (`saken-profile-*.json`), sanitized Diagnostic Info copy, and on-demand GitHub Releases update check.
- **Headless CLI (`saken.exe cli ...`):** Scriptable JSON/text commands for `windows-apps`, `extensions`, `apps`, `apply-list`, `move`, `tasks`, `context-menu`, `traces`, and `autopilot`.
- **Six Full UI Languages & Dual Theme:** English, Spanish, Portuguese, Japanese, Russian, and Simplified Chinese across Obsidian Dark and Porcelain Light modes.
- **Production Hardening:** Strict Content-Security-Policy on production builds, global Vue Error Boundary with non-destructive view recovery, and native Win32 startup/WebView2 diagnostic dialog.
