---
name: add-store-app
description: Add a self-hosted app to the RasPiMen app store. Use when asked to add, change or fix a store app or its Compose template.
---

# Add an app to the store

1. Read the project's official Docker instructions. Do not write the template from memory.
2. Check that every image supports the Pi: `docker buildx imagetools inspect IMAGE` must list `linux/arm64`.
3. Create `internal/store/apps/<id>/compose.yml`:
   - `restart: unless-stopped` for services; keep all data in `./data`
   - settings as `${KEY}`, with a matching field in `app.json`; never a hard-coded password
   - no `container_name`, and no `privileged` unless the app cannot work without it
4. Create `internal/store/apps/<id>/app.json`; copy the structure of `uptime-kuma` (simple) or `nextcloud` (database).
   - choose a default port no other app uses: `grep -rh -A3 '"port"' internal/store/apps`
   - `hidden` + `generate` for internal secrets, `fixedPorts` for ports that cannot be changed
   - Uzbek and English texts, following `.claude/rules/uzbek.md`
5. If the icon is new, add it to `icons` in `web/src/pages/Store.tsx`.
6. Run `go test ./internal/store`; `TestCatalog` checks the template.
