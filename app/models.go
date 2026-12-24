package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ---- configuration ----

type EncryptionConfig struct {
	Algorithm string `json:"algorithm"` // AES128|AES192|AES256
	Mode      string `json:"mode"`      // CBC|ECB|GCM
	Key       string `json:"key"`
	IV        string `json:"iv"`
}

func (e EncryptionConfig) isConfigured() bool {
	return strings.TrimSpace(e.Key) != ""
}

func (e EncryptionConfig) keyLength() int {
	switch e.Algorithm {
	case "AES128":
		return 16
	case "AES192":
		return 24
	case "AES256":
		return 32
	}
	return 16
}

func (e EncryptionConfig) ivLength() int {
	switch e.Mode {
	case "CBC":
		return 16
	case "GCM":
		return 12
	}
	return 0
}

type Config struct {
	ServerURL            string           `json:"serverURL"`
	AppID                string           `json:"appID"`
	ProviderID           string           `json:"providerID"`
	Topic                string           `json:"topic"`
	DeviceKey            string           `json:"deviceKey"`
	StreamToken          string           `json:"streamToken"`
	LastEventID          string           `json:"lastEventID"`
	AutoConnectOnLaunch  bool             `json:"autoConnectOnLaunch"`
	SelectedTab          string           `json:"selectedTab"`
	Encryption           EncryptionConfig `json:"encryption"`
	NotificationSound    *string          `json:"notificationSound,omitempty"`
	NotificationPriority string           `json:"notificationPriority,omitempty"`
	// NotificationPermissionChecked records that the one-time first-launch
	// permission probe has run; afterwards only manual tests refresh it.
	NotificationPermissionChecked bool `json:"notificationPermissionChecked,omitempty"`
	// ServerPingChecked records the one-time first-launch ping; afterwards
	// only manual tests refresh Ping / server info.
	ServerPingChecked bool `json:"serverPingChecked,omitempty"`
	// FirstLaunchDone marks that the one-time first-launch tab reset
	// (always land on overview) has run.
	FirstLaunchDone bool `json:"firstLaunchDone,omitempty"`
}

func defaultConfig() Config {
	return Config{
		ServerURL:   "http://127.0.0.1:8080",
		AppID:       "me.fin.bark.macos",
		ProviderID:  "macos_sse",
		Topic:       "me.fin.bark.macos",
		SelectedTab: "overview",
	}
}

// ---- records ----

type Record struct {
	ID             string    `json:"id"`
	ReceivedAt     time.Time `json:"receivedAt"`
	RemoteID       *string   `json:"remoteID,omitempty"`
	Title          string    `json:"title"`
	Subtitle       string    `json:"subtitle"`
	Body           string    `json:"body"`
	BodyType       string    `json:"bodyType"`
	Group          *string   `json:"group,omitempty"`
	URL            *string   `json:"url,omitempty"`
	IconURL        *string   `json:"iconURL,omitempty"`
	ImageURL       *string   `json:"imageURL,omitempty"`
	CopyText       *string   `json:"copyText,omitempty"`
	SoundName      *string   `json:"soundName,omitempty"`
	Level          string    `json:"level"`
	Volume         *float64  `json:"volume,omitempty"`
	IsCall         bool      `json:"isCall"`
	IsAutoCopy     bool      `json:"isAutoCopy"`
	IsArchive      bool      `json:"isArchive"`
	RawPayload     string    `json:"rawPayload"`
	NotificationID *string   `json:"notificationID,omitempty"`
	CallEnded      bool      `json:"-"`
	LegacyPayload  string    `json:"payload,omitempty"` // read-only legacy key
}

func strPtr(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	v := strings.TrimSpace(s)
	return &v
}
func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
func (r Record) displayTitle() string {
	if t := strings.TrimSpace(r.Title); t != "" {
		return t
	}
	return "未命名推送"
}
func (r Record) displayBody() string {
	if b := strings.TrimSpace(r.Body); b != "" {
		return b
	}
	if s := strings.TrimSpace(r.Subtitle); s != "" {
		return s
	}
	return "无内容"
}
func (r Record) secondaryTag() string {
	for _, v := range []string{deref(r.Group), r.Subtitle} {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
func (r Record) combinedText() string {
	var parts []string
	for _, v := range []string{r.displayTitle(), r.Subtitle, r.Body} {
		if t := strings.TrimSpace(v); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n")
}

// ---- resolved (pre-persistence) ----

type Resolved struct {
	EventID     *string
	RemoteID    *string
	Title       string
	Subtitle    string
	Body        string
	BodyType    string
	Group       *string
	URL         *string
	IconURL     *string
	ImageURL    *string
	CopyText    *string
	SoundName   *string
	Level       string
	Volume      *float64
	IsCall      bool
	IsAutoCopy  bool
	IsArchive   bool
	IsDeleteCmd bool
	RawPayload  string
	ReceivedAt  time.Time
}

func (r Resolved) notificationID() string {
	if r.RemoteID != nil && *r.RemoteID != "" {
		return "bark-remote-" + *r.RemoteID
	}
	if r.EventID != nil && *r.EventID != "" {
		return "bark-event-" + *r.EventID
	}
	return "bark-local-" + newUUID()
}

func (r Resolved) fallbackCopyText() string {
	if r.CopyText != nil && strings.TrimSpace(*r.CopyText) != "" {
		return *r.CopyText
	}
	var parts []string
	for _, v := range []string{r.Title, r.Subtitle, r.Body} {
		if t := strings.TrimSpace(v); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n")
}

func (r Resolved) toRecord() Record {
	id := newUUID()
	nid := r.notificationID()
	return Record{
		ID: id, ReceivedAt: r.ReceivedAt, RemoteID: r.RemoteID,
		Title: r.Title, Subtitle: r.Subtitle, Body: r.Body, BodyType: r.BodyType,
		Group: r.Group, URL: r.URL, IconURL: r.IconURL, ImageURL: r.ImageURL,
		CopyText: r.CopyText, SoundName: r.SoundName, Level: r.Level, Volume: r.Volume,
		IsCall: r.IsCall, IsAutoCopy: r.IsAutoCopy, IsArchive: r.IsArchive,
		RawPayload: r.RawPayload, NotificationID: &nid,
	}
}

// ---- JSON helpers ----

func marshalPretty(v any) (string, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func sortRecords(rs []Record) {
	sort.Slice(rs, func(i, j int) bool { return rs[i].ReceivedAt.After(rs[j].ReceivedAt) })
}

func clamp(v, lo, hi float64) float64 {
	return math.Min(math.Max(v, lo), hi)
}

type clientError struct{ msg string }

func (e *clientError) Error() string { return e.msg }
func errMsg(format string, args ...any) error {
	return &clientError{msg: fmt.Sprintf(format, args...)}
}

var (
	errInvalidServerURL = errors.New("服务端地址无效，请输入完整 URL。")
	errMissingDeviceKey = errors.New("还没有拿到 device key，请先注册当前设备。")
	errMissingToken     = errors.New("还没有拿到 stream token，请先注册当前设备。")
	errInvalidResponse  = errors.New("服务端响应格式无法识别。")
)

func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

func barkConfigPath() string {
	if p := os.Getenv("BARKMAC_CONFIG"); p != "" {
		return p
	}
	return filepath.Join(homeDir(), ".config", "barkmac", "app.json")
}

func legacyDefaultsPath() string {
	return filepath.Join(homeDir(), "Library", "Preferences", "me.fin.bark.macos.plist")
}

func defaultHistoryFile() string {
	return filepath.Join(homeDir(), ".local", "share", "barkmac", "history.json")
}

func defaultAssetCache() string {
	if c := os.Getenv("BARKMAC_ASSET_CACHE"); c != "" {
		return c
	}
	return filepath.Join(homeDir(), "Library", "Caches", "BarkNotificationAssets")
}

func normalizeSoundName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, ".") {
		return raw
	}
	return raw + ".caf"
}

// UnmarshalJSON accepts receivedAt as RFC3339 string (new format) or as a
// numeric Apple-absolute-time value (seconds since 2001-01-01, legacy Swift
// UserDefaults format).
func (r *Record) UnmarshalJSON(data []byte) error {
	type Alias Record
	aux := &struct {
		*Alias
		ReceivedAt json.RawMessage `json:"receivedAt"`
	}{Alias: (*Alias)(r)}
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}
	if aux.ReceivedAt == nil || string(aux.ReceivedAt) == "null" {
		r.ReceivedAt = time.Now()
		return nil
	}
	var s string
	if err := json.Unmarshal(aux.ReceivedAt, &s); err == nil {
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			r.ReceivedAt = t
			return nil
		}
	}
	var f float64
	if err := json.Unmarshal(aux.ReceivedAt, &f); err == nil {
		r.ReceivedAt = time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(f * float64(time.Second)))
		return nil
	}
	return errMsg("receivedAt 格式无法识别")
}
