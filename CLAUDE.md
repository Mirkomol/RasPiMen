# RasPiMen

Web control panel for the Raspberry Pi: one Go binary with an embedded React interface, run by systemd as root.

## Commands

- `make build` / `make release` – interface plus binary for this computer / for arm64 and armv6
- `make mac` – the Mac app, `release/RasPiMen.app`; `ARCHS=x86_64` or `ARCHS=arm64` builds faster
- `make test` – Go tests with the race detector and web unit tests
- `make check` – gofmt, `go vet` for Linux, TypeScript
- `cd web && npm run dev` – interface with live reload; `RASPIMEN_API` points at a running panel

## Architecture

- `cmd/raspimen` – commands (`serve`, `setup-code`, `reset-password`) and wiring
- `internal/server` – routes, sessions, error codes, server-sent events. Handlers stay thin.
- `internal/<feature>` – one package per feature: `sysinfo`, `services`, `docker`, `store`, `projects`, `files`, `terminal`, `gpio`, `network`, `updates`, `chatbots` (Telegram bots of the owner without code), `keepers` (a bot that looks after one container for other people), `bot` (warnings about and control of the Pi), `claude` (Claude Code logins of users and containers). They do not import each other, except `store` and `projects` → `docker`, `bot` → `docker`, `services`, `sysinfo`, `network`, `updates`, `claude`, `claude` and `keepers` → `docker`, and all bot packages → `telegram`, the API client.
- `internal/run` – the only way to start host commands. Arguments never pass through a shell.
- `internal/jobs` – long operations that survive a closed browser
- `web/src/lib/messages.ts` – every interface text, as `[Uzbek, English]`

- `desktop/mac` – the Mac app: opens an SSH tunnel with `/usr/bin/ssh`, gets a one-time ticket (`raspimen ticket`) and shows the panel in a web view

## Conventions

- A new API error gets a sentinel in its package, a code in `known` (`internal/server/server.go`) and an `err_<code>` message.
- New routes are registered with `private`, unless they must work before sign-in.
- Few dependencies: check the standard library first. Metrics stay in memory to spare the SD card.
- Colours come only from the roles in `web/src/index.css`, so that both themes work.

More rules: `.claude/rules/`. To add an app to the store, use the `add-store-app` skill.
