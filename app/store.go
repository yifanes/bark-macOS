package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type store struct {
	mu       sync.Mutex
	config   Config
	history  []Record
	cfgPath  string
	histPath string
}

func newStore() *store {
	s := &store{
		config:   defaultConfig(),
		cfgPath:  barkConfigPath(),
		histPath: defaultHistoryFile(),
	}
	s.config = s.loadConfigLocked()
	s.history = s.loadHistoryLocked()
	sortRecords(s.history)
	return s
}

func (s *store) loadConfigLocked() Config {
	if raw, err := os.ReadFile(s.cfgPath); err == nil && len(raw) > 0 {
		var cfg Config
		if json.Unmarshal(raw, &cfg) == nil && strings.TrimSpace(cfg.ServerURL) != "" {
			return cfg
		}
	}
	// Legacy migration: UserDefaults plist (Swift version).
	if cfg, ok := legacyConfig(); ok {
		_ = s.saveConfigLocked(cfg)
		return cfg
	}
	return defaultConfig()
}

func (s *store) loadHistoryLocked() []Record {
	// Prefer new JSON file.
	if raw, err := os.ReadFile(s.histPath); err == nil {
		var rs []Record
		if json.Unmarshal(raw, &rs) == nil {
			return rs
		}
	}
	// Legacy: UserDefaults plist notificationHistory.
	if rs, ok := legacyHistory(); ok {
		_ = s.saveHistoryLocked(rs)
		return rs
	}
	return nil
}

func (s *store) saveConfigLocked(cfg Config) error {
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.cfgPath, raw, 0o600)
}

func (s *store) saveHistoryLocked(rs []Record) error {
	raw, err := json.MarshalIndent(rs, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.histPath, raw, 0o600)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".bark-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(perm); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *store) getConfig() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.config
}

func (s *store) updateConfig(fn func(*Config)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.config)
	_ = s.saveConfigLocked(s.config)
}

func (s *store) setConfig(cfg Config) {
	s.updateConfig(func(c *Config) { *c = cfg })
}

func (s *store) getHistory() []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Record, len(s.history))
	copy(out, s.history)
	sortRecords(out)
	return out
}

func (s *store) upsertRecord(r Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, existing := range s.history {
		if r.RemoteID != nil && *r.RemoteID != "" && existing.RemoteID != nil && *existing.RemoteID == *r.RemoteID {
			s.history[i] = r
			_ = s.saveHistoryLocked(s.history)
			return
		}
	}
	s.history = append([]Record{r}, s.history...)
	if len(s.history) > 200 {
		s.history = s.history[:200]
	}
	_ = s.saveHistoryLocked(s.history)
}

func (s *store) deleteRecord(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.history {
		if r.ID == id {
			s.history = append(s.history[:i], s.history[i+1:]...)
			_ = s.saveHistoryLocked(s.history)
			return true
		}
	}
	return false
}

func (s *store) deleteByRemoteID(remoteID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var kept []Record
	for _, r := range s.history {
		if r.RemoteID != nil && *r.RemoteID == remoteID {
			continue
		}
		kept = append(kept, r)
	}
	s.history = kept
	_ = s.saveHistoryLocked(s.history)
}

func (s *store) clearHistory() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = nil
	_ = s.saveHistoryLocked(nil)
}

func (s *store) clearOlderThan(age time.Duration, now time.Time) int {
	cutoff := now.Add(-age)
	s.mu.Lock()
	defer s.mu.Unlock()
	var kept []Record
	removed := 0
	for _, r := range s.history {
		if r.ReceivedAt.Before(cutoff) {
			removed++
		} else {
			kept = append(kept, r)
		}
	}
	s.history = kept
	_ = s.saveHistoryLocked(s.history)
	return removed
}

func historyKey(r Record) string {
	if r.RemoteID != nil && *r.RemoteID != "" {
		return "remote:" + *r.RemoteID
	}
	return "local:" + r.ID
}

func (s *store) mergeImported(imported []Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	merged := map[string]Record{}
	for _, r := range append(append([]Record{}, s.history...), imported...) {
		k := historyKey(r)
		if existing, ok := merged[k]; ok {
			if existing.ReceivedAt.After(r.ReceivedAt) {
				merged[k] = existing
			} else {
				merged[k] = r
			}
		} else {
			merged[k] = r
		}
	}
	s.history = make([]Record, 0, len(merged))
	for _, r := range merged {
		s.history = append(s.history, r)
	}
	sortRecords(s.history)
	if len(s.history) > 200 {
		s.history = s.history[:200]
	}
	_ = s.saveHistoryLocked(s.history)
}

// ---- asset cache (replacement for BarkNotificationAssetStore) ----

type assetStore struct {
	dir string
}

func newAssetStore() *assetStore { return &assetStore{dir: defaultAssetCache()} }

func (a *assetStore) cachedURL(iconURL, imageURL *string) string {
	u := pickAssetURL(iconURL, imageURL)
	if u == "" {
		return ""
	}
	if strings.HasPrefix(u, "file://") || strings.HasPrefix(u, "/") {
		return u
	}
	prefix := assetPrefix(u)
	entries, _ := os.ReadDir(a.dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			return filepath.Join(a.dir, e.Name())
		}
	}
	return ""
}

func pickAssetURL(icon, image *string) string {
	if image != nil && strings.TrimSpace(*image) != "" {
		return strings.TrimSpace(*image)
	}
	if icon != nil && strings.TrimSpace(*icon) != "" {
		return strings.TrimSpace(*icon)
	}
	return ""
}

func assetPrefix(u string) string {
	sum := sha256.Sum256([]byte(u))
	return "image-" + hex.EncodeToString(sum[:]) + "."
}
