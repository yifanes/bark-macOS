package main

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"

	"path/filepath"
	"testing"
	"time"
)

func TestSSEParser(t *testing.T) {
	st := newSSEState()
	var msgs []SSEMessage
	for _, line := range []string{"id: 42", "event: notification", "data: {\"title\":\"Hi\"}", ""} {
		if m := parseSSELine(line, st); m != nil {
			msgs = append(msgs, *m)
		}
	}
	if len(msgs) != 1 || msgs[0].Event != "notification" || msgs[0].Data != `{"title":"Hi"}` || msgs[0].ID == nil || *msgs[0].ID != "42" {
		t.Fatalf("bad SSE parse: %+v", msgs)
	}
}

func TestResolverBasic(t *testing.T) {
	r := payloadResolver{enc: EncryptionConfig{Algorithm: "AES128", Mode: "CBC"}}
	raw := map[string]any{
		"title": "Alert", "body": "Something happened", "level": "critical",
		"volume": "0.5", "call": true, "autocopy": true, "sound": "glass",
	}
	res, err := r.resolve(raw, nil, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if res.Title != "Alert" || res.Level != "critical" || !res.IsCall || !res.IsAutoCopy {
		t.Fatalf("bad resolve: %+v", res)
	}
	if res.Volume == nil || *res.Volume != 0.5 {
		t.Fatalf("bad volume: %v", res.Volume)
	}
	if res.SoundName == nil || *res.SoundName != "glass.caf" {
		t.Fatalf("bad sound: %v", res.SoundName)
	}
}

func TestResolverMarkdown(t *testing.T) {
	r := payloadResolver{}
	res, err := r.resolve(map[string]any{"markdown": "**bold** text", "title": "T"}, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if res.BodyType != "markdown" || res.Body != "bold text" {
		t.Fatalf("bad markdown: %+v", res)
	}
}

func TestDecryptCBC(t *testing.T) {
	key := "1234567890abcdef"
	iv := "fedcba0987654321"
	plain, _ := json.Marshal(map[string]any{"title": "Secret", "body": "hidden"})
	block, _ := aes.NewCipher([]byte(key))
	paddedPlain := padded(plain)
	ct := make([]byte, len(paddedPlain))
	mode := cipher.NewCBCEncrypter(block, []byte(iv))
	mode.CryptBlocks(ct, paddedPlain)
	enc := EncryptionConfig{Algorithm: "AES128", Mode: "CBC", Key: key, IV: iv}
	r := payloadResolver{enc: enc}
	res, err := r.resolve(map[string]any{"ciphertext": base64.StdEncoding.EncodeToString(ct)}, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if res.Title != "Secret" || res.Body != "hidden" {
		t.Fatalf("bad decrypt: %+v", res)
	}
}

func TestDecryptGCM(t *testing.T) {
	key := "1234567890abcdef"
	iv := "123456789012"
	plain, _ := json.Marshal(map[string]any{"title": "GCM"})
	block, _ := aes.NewCipher([]byte(key))
	aead, _ := cipher.NewGCM(block)
	ct := aead.Seal(nil, []byte(iv), plain, nil)
	r := payloadResolver{enc: EncryptionConfig{Algorithm: "AES128", Mode: "GCM", Key: key, IV: iv}}
	res, err := r.resolve(map[string]any{"ciphertext": base64.StdEncoding.EncodeToString(ct)}, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if res.Title != "GCM" {
		t.Fatalf("bad GCM decrypt: %+v", res)
	}
}

func padded(b []byte) []byte {
	n := 16 - len(b)%16
	out := make([]byte, len(b)+n)
	copy(out, b)
	for i := len(b); i < len(out); i++ {
		out[i] = byte(n)
	}
	return out
}

func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := &store{config: defaultConfig(), cfgPath: filepath.Join(dir, "app.json"), histPath: filepath.Join(dir, "history.json")}
	s.config.ServerURL = "http://example.test"
	s.config.DeviceKey = "dev-1"
	_ = s.saveConfigLocked(s.config)
	s.upsertRecord(Record{ID: "1", ReceivedAt: time.Now(), Title: "Hello", Body: "World", BodyType: "plainText", Level: "active", IsArchive: true, RawPayload: "{}"})
	s2 := &store{cfgPath: s.cfgPath, histPath: s.histPath}
	s2.config = s2.loadConfigLocked()
	s2.history = s2.loadHistoryLocked()
	if s2.config.ServerURL != "http://example.test" || s2.config.DeviceKey != "dev-1" {
		t.Fatalf("bad config reload: %+v", s2.config)
	}
	if len(s2.history) != 1 || s2.history[0].Title != "Hello" {
		t.Fatalf("bad history reload: %+v", s2.history)
	}
}

func TestHTTPConfigAndRecords(t *testing.T) {
	t.Setenv("BARKMAC_CONFIG", filepath.Join(t.TempDir(), "app.json"))
	t.Setenv("BARKMAC_ASSET_CACHE", t.TempDir())
	srv := newAppServer()
	mux := http.NewServeMux()
	srv.register(mux)

	put := httptest.NewRequest("PUT", "/app-api/config", strings.NewReader(`{"serverURL":"http://127.0.0.1:9999","appID":"me.fin.bark.macos","providerID":"macos_sse","topic":"me.fin.bark.macos"}`))
	// Fix: config fields are camelCase in JSON tags.
	put.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, put)
	if rr.Code != 200 {
		t.Fatalf("PUT config: %d %s", rr.Code, rr.Body.String())
	}
	get := httptest.NewRecorder()
	mux.ServeHTTP(get, httptest.NewRequest("GET", "/app-api/config", nil))
	if !strings.Contains(get.Body.String(), "127.0.0.1:9999") {
		t.Fatalf("GET config: %s", get.Body.String())
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/app-api/records", nil))
	if rec.Code != 200 {
		t.Fatalf("GET records: %d %s", rec.Code, rec.Body.String())
	}
}
