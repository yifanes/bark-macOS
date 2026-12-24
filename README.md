# BarkMac

macOS menu-bar client for self-hosted Bark servers. Receives pushes over SSE,
delivers native notifications, plays sounds, and keeps a searchable history.

## Stack

- Go + Wails v3 (Web UI, same shape as KeyRelay)
- Native HTML/CSS/JS embedded in the binary — no frontend build step
- cgo bridge to `UserNotifications` / `NSSound` / `ServiceManagement`

## Features

- Server config + ping/info test
- Device registration (device key / stream token)
- SSE event stream with reconnect + `Last-Event-ID` resume
- Payload resolution: markdown, level/volume, call playback, auto-copy,
  archive/delete commands, icon/image attachments
- AES-128/192/256 (CBC/ECB/GCM) ciphertext decryption
- History: search, group-by / by-time toggle, collapsible groups, curl replay per record (max 200)
- Notification authorization, launch-at-login, auto-connect on launch
- First-run migration from the Swift version's `me.fin.bark.macos` UserDefaults

## Screenshots

| Home | Device |
|---|---|
| ![Home](docs/screenshots/home.png) | ![Device](docs/screenshots/device.png) |

| Records | System notification |
|---|---|
| ![Records](docs/screenshots/records.png) | ![System notification](docs/screenshots/notification.png) |

## Build

```bash
cd app && ./build.sh        # -> dist/BarkMac.app
GOTOOLCHAIN=local go test ./...
```

## Headless (UI testing)

```bash
BARKMAC_HEADLESS=1 BARKMAC_HEADLESS_ADDR=127.0.0.1:18191 ./dist/BarkMac.app/Contents/MacOS/BarkMac
```

Serves the same page and `/app-api/*` over HTTP.

## Config

`~/.config/barkmac/app.json` (0600). History: `~/.local/share/barkmac/history.json`.

## Credits

Thanks to **muse-glimmer-1.5** — this whole project (rewrite, UI, debugging,
and this README) was built by that model running on a private self-hosted
deployment. No cloud model was involved.
