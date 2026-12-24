package main

import (
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

const appVersion = "2.0.0"

func main() {
	nativeEnableClickThrough()
	api := newAppServer()
	mux := http.NewServeMux()
	api.register(mux)

	sub, err := fs.Sub(assetsFS, "assets")
	if err != nil {
		log.Fatal(err)
	}
	fileServer := http.FileServer(http.FS(sub))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/app-api/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		fileServer.ServeHTTP(w, r)
	}))

	if os.Getenv("BARKMAC_HEADLESS") != "" {
		addr := os.Getenv("BARKMAC_HEADLESS_ADDR")
		if addr == "" {
			addr = "127.0.0.1:18191"
		}
		nativeRegisterCategories()
		nativeInstallDelegate()
		installBundledSounds()
		go func() {
			for {
				api.drainNotificationResponses()
				time.Sleep(200 * time.Millisecond)
			}
		}()
		cfg := api.store.getConfig()
		if cfg.AutoConnectOnLaunch && cfg.DeviceKey != "" && cfg.StreamToken != "" {
			_ = api.stream.connect(cfg)
		}
		log.Printf("headless UI on http://%s", addr)
		log.Fatal(http.ListenAndServe(addr, mux))
	}

	app := application.New(application.Options{
		Name:        "BarkMac",
		Description: "macOS client for self-hosted Bark servers",
		Assets:      application.AssetOptions{Handler: mux},
		Mac:         application.MacOptions{ActivationPolicy: application.ActivationPolicyRegular},
	})

	appMenu := application.NewMenu()
	appMenu.AddRole(application.AppMenu)
	appMenu.AddRole(application.EditMenu)
	appMenu.AddRole(application.WindowMenu)
	app.Menu.Set(appMenu)

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      "main",
		Title:     "BarkMac",
		URL:       "/?app=1",
		Width:     1040,
		Height:    820,
		MinWidth:  760,
		MinHeight: 560,
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarHiddenInset,
			CollectionBehavior: application.MacWindowCollectionBehaviorMoveToActiveSpace |
				application.MacWindowCollectionBehaviorFullScreenPrimary,
		},
		BackgroundColour: application.RGBA{Red: 244, Green: 244, Blue: 246, Alpha: 255},
	})

	showMain := func() {
		application.InvokeSync(func() {
			win.Show()
			win.Focus()
		})
	}

	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		nativeRegisterCategories()
		nativeInstallDelegate()
		installBundledSounds()
		go func() {
			for {
				api.drainNotificationResponses()
				time.Sleep(200 * time.Millisecond)
			}
		}()
		cfg := api.store.getConfig()
		if cfg.AutoConnectOnLaunch && cfg.DeviceKey != "" && cfg.StreamToken != "" {
			_ = api.stream.connect(cfg)
		}
		go func() {
			time.Sleep(120 * time.Millisecond)
			showMain()
		}()
	})

	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		win.Hide()
	})

	app.Event.RegisterApplicationEventHook(events.Mac.ApplicationShouldHandleReopen, func(e *application.ApplicationEvent) {
		showMain()
		e.Cancel()
	})

	tray := app.SystemTray.New()
	tray.SetTooltip("BarkMac")
	tray.SetTemplateIcon(trayIcon)

	menu := app.NewMenu()
	menu.Add("打开 BarkMac").OnClick(func(*application.Context) { showMain() })
	menu.Add("连接 / 断开事件流").OnClick(func(*application.Context) {
		if api.stream.running() {
			api.stream.disconnect()
		} else {
			_ = api.stream.connect(api.store.getConfig())
		}
	})
	menu.AddSeparator()
	menu.Add("退出 BarkMac").OnClick(func(*application.Context) { app.Quit() })
	tray.SetMenu(menu)
	tray.OnClick(func() { showMain() })

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
