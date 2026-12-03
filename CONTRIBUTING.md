# Contributing to Saken Uninstaller

Thank you for helping improve **Saken Uninstaller**!

## Prerequisites (Windows 10/11)

- **Go** 1.26+
- **Node.js** 20+ (22 LTS recommended)
- **Wails CLI v2** (`go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1`)
- **Microsoft Edge WebView2 Runtime** (preinstalled on Windows 10/11)

## Development Workflow

```powershell
# Start live Wails + Vite hot-reload dev mode
wails dev

# Backend static analysis & full Go test suite
go vet ./...
go test -count=1 ./...

# Frontend tests (unit + UI) & production typecheck/build
npm --prefix frontend test
npm --prefix frontend run build
```

## Engineering & Safety Standards

1. **Protect user data first:** Never weaken path/Registry/reparse-point safety checks, Recycle Bin defaults, or `.reg` backup flows. Any destructive path added to `internal/system` must include unit tests covering boundary and refusal cases.
2. **Preserve dual-theme & 6-locale parity:**
   - Do not use hardcoded dark classes like `bg-zinc-800` or `border-zinc-700` inside `frontend/src/components/` — use semantic tokens (`bg-canvas`, `bg-surface`, `border-border`, etc.).
   - Keep all 6 translation files (`en`, `es`, `ja`, `pt`, `ru`, `zh`) synchronized with identical keys and `{placeholder}` tokens (`npm --prefix frontend run test:unit` enforces this).
3. **Keep startup and runtime fast:** Avoid synchronous disk/WMI scans on the UI boot thread and avoid adding background daemons.

## Pull Request Checklist

- [ ] `go vet ./...` passes for `amd64` and `arm64`.
- [ ] `go test -count=1 ./...` passes completely.
- [ ] `npm --prefix frontend run test` and `npm --prefix frontend run build` succeed cleanly.
- [ ] PR is focused, minimal, and includes regression tests for bug fixes or security hardening.
