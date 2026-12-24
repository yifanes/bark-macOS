package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	status := 500
	msg := err.Error()
	if ae, ok := err.(*apiError); ok {
		status, msg = ae.Status, ae.Msg
	}
	writeJSON(w, status, map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return badRequest("读取请求体失败")
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return badRequest("请求体为空")
	}
	return json.Unmarshal(body, v)
}

type appServer struct {
	store  *store
	client *barkClient
	stream *streamManager
	events chan Record
}

func newAppServer() *appServer {
	s := newStore()
	events := make(chan Record, 64)
	srv := &appServer{store: s, client: newBarkClient(), events: events}
	srv.stream = newStreamManager(nil)
	srv.stream.onLastID = func(id string) {
		s.updateConfig(func(c *Config) { c.LastEventID = id })
	}
	srv.stream.onEvent = func(r Record) {
		if r.IsArchive {
			srv.store.upsertRecord(r)
		}
		select {
		case srv.events <- r:
		default:
		}
	}
	return srv
}

func (a *appServer) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /app-api/config", a.handleGetConfig)
	mux.HandleFunc("PUT /app-api/config", a.handlePutConfig)
	mux.HandleFunc("GET /app-api/health", a.handleHealth)
	mux.HandleFunc("POST /app-api/ping", a.handlePing)
	mux.HandleFunc("POST /app-api/register", a.handleRegister)
	mux.HandleFunc("POST /app-api/stream/connect", a.handleConnect)
	mux.HandleFunc("POST /app-api/stream/disconnect", a.handleDisconnect)
	mux.HandleFunc("GET /app-api/stream/status", a.handleStreamStatus)
	mux.HandleFunc("GET /app-api/records", a.handleListRecords)
	mux.HandleFunc("DELETE /app-api/records/{id}", a.handleDeleteRecord)
	mux.HandleFunc("DELETE /app-api/records", a.handleClearRecords)
	mux.HandleFunc("POST /app-api/records/clear-older", a.handleClearOlder)
	mux.HandleFunc("GET /app-api/records/export", a.handleExportRecords)
	mux.HandleFunc("POST /app-api/records/import", a.handleImportRecords)
	mux.HandleFunc("POST /app-api/notifications/request-auth", a.handleRequestAuth)
	mux.HandleFunc("GET /app-api/notifications/settings", a.handleNotificationSettings)
	mux.HandleFunc("POST /app-api/notifications/open-settings", a.handleOpenNotificationSettings)
	mux.HandleFunc("POST /app-api/notifications/test", a.handleTestNotification)
	mux.HandleFunc("GET /app-api/launch-at-login", a.handleLaunchAtLoginStatus)
	mux.HandleFunc("POST /app-api/launch-at-login/enable", a.handleEnableLaunch)
	mux.HandleFunc("POST /app-api/launch-at-login/disable", a.handleDisableLaunch)
	mux.HandleFunc("POST /app-api/launch-at-login/open-settings", a.handleOpenLoginSettings)
	mux.HandleFunc("POST /app-api/clipboard", a.handleClipboard)
	mux.HandleFunc("POST /app-api/open-url", a.handleOpenURL)
	mux.HandleFunc("GET /app-api/events", a.handleSSEEvents)
	mux.HandleFunc("/app-api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, badRequest("未知接口"))
	})
}

func (a *appServer) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, a.store.getConfig())
}

func (a *appServer) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	var cfg Config
	if err := readJSON(r, &cfg); err != nil {
		writeErr(w, err)
		return
	}
	if strings.TrimSpace(cfg.ServerURL) == "" {
		writeErr(w, badRequest("服务端地址不能为空"))
		return
	}
	a.store.setConfig(cfg)
	writeJSON(w, 200, cfg)
}

func (a *appServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	cfg := a.store.getConfig()
	msg, err := a.client.ping(cfg)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"message": msg})
}

func (a *appServer) handlePing(w http.ResponseWriter, r *http.Request) {
	cfg := a.store.getConfig()
	msg, err := a.client.ping(cfg)
	if err != nil {
		writeErr(w, err)
		return
	}
	info, infoErr := a.client.info(cfg)
	resp := map[string]any{"message": msg}
	if infoErr == nil {
		resp["info"] = info
	}
	writeJSON(w, 200, resp)
}

func (a *appServer) handleRegister(w http.ResponseWriter, r *http.Request) {
	cfg := a.store.getConfig()
	data, err := a.client.register(cfg)
	if err != nil {
		writeErr(w, err)
		return
	}
	a.store.updateConfig(func(c *Config) {
		if data.DeviceKey != nil && *data.DeviceKey != "" {
			c.DeviceKey = *data.DeviceKey
		} else if data.Key != nil && *data.Key != "" {
			c.DeviceKey = *data.Key
		}
		if data.StreamToken != nil && *data.StreamToken != "" {
			c.StreamToken = *data.StreamToken
		}
	})
	writeJSON(w, 200, data)
}

func (a *appServer) handleConnect(w http.ResponseWriter, r *http.Request) {
	if err := a.stream.connect(a.store.getConfig()); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "连接中…"})
}

func (a *appServer) handleDisconnect(w http.ResponseWriter, r *http.Request) {
	a.stream.disconnect()
	writeJSON(w, 200, map[string]string{"status": "已断开"})
}

func (a *appServer) handleStreamStatus(w http.ResponseWriter, r *http.Request) {
	status, lastErr := a.stream.state()
	writeJSON(w, 200, map[string]any{"status": status, "error": lastErr, "running": a.stream.running()})
}

func (a *appServer) handleListRecords(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, a.store.getHistory())
}

func (a *appServer) handleDeleteRecord(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !a.store.deleteRecord(id) {
		writeErr(w, badRequest("记录不存在"))
		return
	}
	// Best-effort delivered-notification cleanup by ID lookup is handled by
	// remoteID in the store path; here we only drop the history entry.
	writeJSON(w, 200, map[string]string{"status": "已删除"})
}

func (a *appServer) handleClearRecords(w http.ResponseWriter, r *http.Request) {
	a.store.clearHistory()
	writeJSON(w, 200, map[string]string{"status": "已清空"})
}

func (a *appServer) handleClearOlder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Days int `json:"days"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	if req.Days <= 0 {
		writeErr(w, badRequest("days 必须大于 0"))
		return
	}
	n := a.store.clearOlderThan(time.Duration(req.Days)*24*time.Hour, time.Now())
	writeJSON(w, 200, map[string]any{"removed": n})
}

func (a *appServer) handleExportRecords(w http.ResponseWriter, r *http.Request) {
	raw, _ := json.MarshalIndent(a.store.getHistory(), "", "  ")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="bark-history-%s.json"`, time.Now().Format("20060102-150405")))
	_, _ = w.Write(raw)
}

func (a *appServer) handleImportRecords(w http.ResponseWriter, r *http.Request) {
	var rs []Record
	if err := readJSON(r, &rs); err != nil {
		writeErr(w, err)
		return
	}
	a.store.mergeImported(rs)
	writeJSON(w, 200, map[string]any{"imported": len(rs)})
}

func (a *appServer) handleRequestAuth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]bool{"granted": nativeRequestAuth()})
}

func (a *appServer) handleNotificationSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, nativeNotificationSettings())
}

func (a *appServer) handleOpenNotificationSettings(w http.ResponseWriter, r *http.Request) {
	nativeOpenNotificationSettings()
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

func (a *appServer) handleTestNotification(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Sound *string `json:"sound"`
	}
	_ = readJSON(r, &req)
	sound := "chime"
	if req.Sound != nil && strings.TrimSpace(*req.Sound) != "" {
		sound = normalizeSoundName(*req.Sound)
	}
	payload := map[string]any{
		"identifier": "bark-test-" + newUUID(),
		"title":      "Bark 本地通知测试",
		"subtitle":   "macOS Client",
		"body":       "如果横幅和声音都正常，说明本地通知与声音播放链路都已就绪。",
		"level":      "active",
		"sound":      sound,
		"userInfo":   map[string]any{"bark.title": "Bark 本地通知测试", "bark.subtitle": "macOS Client", "bark.body": "测试通知", "bark.level": "active", "bark.is_call": false},
	}
	_ = nativeDeliver(payload)
	nativePlayOnce(sound, 1.0)
	writeJSON(w, 200, map[string]string{"status": "已触发"})
}

func (a *appServer) handleLaunchAtLoginStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"enabled": nativeLaunchStatus() == 1, "status": nativeLaunchStatus()})
}

func (a *appServer) handleEnableLaunch(w http.ResponseWriter, r *http.Request) {
	ok := nativeRegisterLaunch()
	writeJSON(w, 200, map[string]any{"enabled": ok, "status": nativeLaunchStatus()})
}

func (a *appServer) handleDisableLaunch(w http.ResponseWriter, r *http.Request) {
	ok := nativeUnregisterLaunch()
	writeJSON(w, 200, map[string]any{"enabled": !ok, "status": nativeLaunchStatus()})
}

func (a *appServer) handleOpenLoginSettings(w http.ResponseWriter, r *http.Request) {
	nativeOpenLoginItems()
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

func (a *appServer) handleClipboard(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		writeErr(w, badRequest("内容为空"))
		return
	}
	if err := copyToClipboard(req.Text); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

func (a *appServer) handleOpenURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	if u, err := url.Parse(strings.TrimSpace(req.URL)); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		writeErr(w, badRequest("URL 无效"))
		return
	}
	nativeOpenURL(req.URL)
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

// handleSSEEvents bridges new records to the Web UI as server-sent events.
func (a *appServer) handleSSEEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, badRequest("服务器不支持 SSE"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case rec := <-a.events:
			b, err := json.Marshal(rec)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: record\ndata: %s\n\n", b)
			flusher.Flush()
		case <-time.After(25 * time.Second):
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func sha256Sum(s string) [32]byte { return sha256.Sum256([]byte(s)) }

func strVal2(v any) string { return fmt.Sprintf("%v", v) }

// drainNotificationResponses handles UNUserNotificationCenter actions that
// the native delegate stashes (copy / open / default).
func (a *appServer) drainNotificationResponses() {
	for {
		action, userInfoJSON, ok := nativeDrainResponse()
		if !ok {
			return
		}
		var m map[string]any
		if json.Unmarshal([]byte(userInfoJSON), &m) != nil {
			continue
		}
		switch action {
		case "copy":
			text := ""
			if v, ok := m["bark.copy_text"].(string); ok {
				text = v
			}
			if strings.TrimSpace(text) == "" {
				var parts []string
				for _, k := range []string{"bark.title", "bark.subtitle", "bark.body"} {
					if sv, ok := m[k].(string); ok && strings.TrimSpace(sv) != "" {
						parts = append(parts, sv)
					}
				}
				text = strings.Join(parts, "\n")
			}
			if text != "" {
				_ = copyToClipboard(text)
			}
		case "open", "com.apple.UNNotificationDefaultActionIdentifier":
			if u, ok := m["bark.url"].(string); ok && strings.TrimSpace(u) != "" {
				nativeOpenURL(strings.TrimSpace(u))
			} else {
				// No URL: surface the app window.
				nativeActivate()
			}
		}
	}
}
