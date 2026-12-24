package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// streamManager owns the SSE connection and applies incoming payloads.
type streamManager struct {
	mu        sync.Mutex
	ctx       context.Context
	cancel    context.CancelFunc
	status    string
	lastError string
	onEvent   func(Record)
	onLastID  func(string)
}

func newStreamManager(onEvent func(Record)) *streamManager {
	return &streamManager{status: "未连接", onEvent: onEvent}
}

func (m *streamManager) state() (string, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status, m.lastError
}

func (m *streamManager) running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ctx != nil
}

func (m *streamManager) connect(cfg Config) error {
	m.mu.Lock()
	if m.ctx != nil {
		m.mu.Unlock()
		return nil
	}
	if strings.TrimSpace(cfg.DeviceKey) == "" {
		m.mu.Unlock()
		return errMissingDeviceKey
	}
	if strings.TrimSpace(cfg.StreamToken) == "" {
		m.mu.Unlock()
		return errMissingToken
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.ctx, m.cancel = ctx, cancel
	m.status = "连接中…"
	m.mu.Unlock()

	go m.loop(ctx, cfg)
	return nil
}

func (m *streamManager) disconnect() {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
	}
	m.ctx, m.cancel = nil, nil
	m.status = "已断开"
	m.mu.Unlock()
}

func (m *streamManager) setStatus(s string) {
	m.mu.Lock()
	m.status = s
	m.mu.Unlock()
}

func (m *streamManager) loop(ctx context.Context, cfg Config) {
	client := newBarkClient()
	attempt := 0
	for {
		select {
		case <-ctx.Done():
			m.setStatus("已断开")
			return
		default:
		}
		err := client.consumeEvents(ctx, cfg, func(msg SSEMessage) {
			m.handleMessage(ctx, cfg, msg)
		})
		_ = err
		if ctx.Err() != nil {
			m.setStatus("已断开")
			return
		}
		attempt++
		delay := reconnectDelay(attempt)
		m.setStatus(fmt.Sprintf("重连中，%d 秒后重试", int(delay.Seconds())))
		select {
		case <-ctx.Done():
			m.setStatus("已断开")
			return
		case <-time.After(delay):
		}
	}
}

func (m *streamManager) handleMessage(ctx context.Context, cfg Config, msg SSEMessage) {
	if msg.ID != nil && *msg.ID != "" && m.onLastID != nil {
		m.onLastID(*msg.ID)
	}
	if msg.Event != "notification" {
		m.setStatus("已连接")
		return
	}
	m.setStatus("已连接")
	var event map[string]any
	dec := json.NewDecoder(strings.NewReader(msg.Data))
	dec.UseNumber()
	if err := dec.Decode(&event); err != nil {
		return
	}
	payload := event
	if inner, ok := event["payload"].(map[string]any); ok {
		payload = inner
	}
	resolver := payloadResolver{enc: cfg.Encryption}
	res, err := resolver.resolve(payload, msg.ID, time.Now())
	if err != nil {
		return
	}
	applyResolved(res, cfg)
	if m.onEvent != nil {
		m.onEvent(res.toRecord())
	}
}

func reconnectDelay(attempt int) time.Duration {
	steps := []time.Duration{1 * time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second, 20 * time.Second, 30 * time.Second}
	idx := attempt - 1
	if idx > len(steps)-1 {
		idx = len(steps) - 1
	}
	if idx < 0 {
		idx = 0
	}
	return steps[idx] + time.Duration(float64(time.Second)*0.8*rand01())
}

func rand01() float64 {
	// Deterministic-ish jitter source without importing math/rand for a tiny range.
	n := time.Now().UnixNano()
	return float64(n%1000) / 1000.0
}

// ---- notification application ----

var (
	assets   = newAssetStore()
	callMu   sync.Mutex
	callStop chan struct{}
	callID   string
)

func applyResolved(res Resolved, cfg Config) {
	if res.IsDeleteCmd {
		if res.RemoteID != nil && *res.RemoteID != "" {
			stopCallPlayback(*res.RemoteID)
			nativeRemoveDelivered([]string{"bark-remote-" + *res.RemoteID})
			// History removal is handled by the API layer via event.
		}
		return
	}
	if res.IsAutoCopy {
		if text := res.fallbackCopyText(); strings.TrimSpace(text) != "" {
			_ = copyToClipboard(text)
		}
	}
	deliverLocal(res, cfg)
	if res.IsCall && res.SoundName != nil {
		startCallPlayback(res)
	} else if !res.IsCall && res.SoundName != nil {
		// Non-call sounds with explicit soundName are played by the
		// notification sound itself when system sound is used; when a
		// custom sound is set, play once via NSSound as Swift did.
		if shouldUseSystemSound(res) {
			// system sound already set in deliverLocal
		} else {
			playOnce(res)
		}
	}
}

func shouldUseSystemSound(res Resolved) bool {
	if res.Level == "passive" {
		return false
	}
	return res.SoundName == nil
}

func playOnce(res Resolved) {
	if res.SoundName == nil {
		return
	}
	vol := float32(1.0)
	if res.Level == "critical" {
		v := 0.5
		if res.Volume != nil {
			v = *res.Volume
		}
		vol = float32(v)
	}
	nativePlayOnce(*res.SoundName, vol)
}

func startCallPlayback(res Resolved) {
	stopCallPlayback("")
	callMu.Lock()
	callID = deref(res.RemoteID)
	callStop = make(chan struct{})
	stop := callStop
	callMu.Unlock()
	go func() {
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case <-stop:
				return
			default:
			}
			if res.SoundName != nil {
				vol := float32(1.0)
				if res.Level == "critical" && res.Volume != nil {
					vol = float32(*res.Volume)
				}
				nativePlayOnce(*res.SoundName, vol)
			}
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Second):
			}
		}
	}()
}

func stopCallPlayback(remoteID string) {
	callMu.Lock()
	if remoteID != "" && callID != remoteID {
		callMu.Unlock()
		return
	}
	if callStop != nil {
		close(callStop)
	}
	callStop = nil
	callID = ""
	callMu.Unlock()
}

func deliverLocal(res Resolved, cfg Config) {
	userInfo := map[string]any{
		"bark.title": res.Title, "bark.subtitle": res.Subtitle, "bark.body": res.Body,
		"bark.level": res.Level, "bark.is_call": res.IsCall,
	}
	if res.RemoteID != nil {
		userInfo["bark.remote_id"] = *res.RemoteID
	}
	if res.URL != nil {
		userInfo["bark.url"] = *res.URL
	}
	if res.CopyText != nil {
		userInfo["bark.copy_text"] = *res.CopyText
	}
	if res.SoundName != nil {
		userInfo["bark.sound_name"] = *res.SoundName
	}
	payload := map[string]any{
		"identifier": res.notificationID(),
		"title":      res.Title,
		"subtitle":   res.Subtitle,
		"body":       res.Body,
		"level":      res.Level,
		"userInfo":   userInfo,
	}
	if res.Level == "critical" && res.Volume != nil {
		payload["volume"] = *res.Volume
	}
	if shouldUseSystemSound(res) {
		if res.SoundName == nil {
			payload["sound"] = ""
		}
	} else if res.SoundName != nil {
		payload["sound"] = *res.SoundName
	}
	if icon := assetCacheURL(res); icon != "" {
		payload["attachments"] = []map[string]any{{"identifier": "image", "path": icon}}
	}
	_ = nativeDeliver(payload)
}

func assetCacheURL(res Resolved) string {
	return assets.cachedURL(res.IconURL, res.ImageURL)
}

// fetchAsset downloads icon/image into the cache (fire-and-forget from handlers).
func fetchAsset(res Resolved) {
	u := pickAssetURL(res.IconURL, res.ImageURL)
	if u == "" || strings.HasPrefix(u, "file://") || strings.HasPrefix(u, "/") {
		return
	}
	parsed, err := url.Parse(u)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(u)
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp != nil {
			resp.Body.Close()
		}
		return
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return
	}
	_ = os.MkdirAll(assets.dir, 0o755)
	ext := filepath.Ext(parsed.Path)
	if ext == "" {
		ext = ".png"
	}
	_ = os.WriteFile(filepath.Join(assets.dir, "image-"+assetHash(u)+ext), data, 0o644)
}

func assetHash(u string) string {
	sum := sha256Sum(u)
	return fmt.Sprintf("%x", sum)
}
