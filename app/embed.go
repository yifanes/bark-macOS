package main

import "embed"

//go:embed assets
var assetsFS embed.FS

//go:embed assets/tray.png
var trayIcon []byte

//go:embed sounds/*.caf
var soundsFS embed.FS
