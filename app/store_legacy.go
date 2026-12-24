package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

// legacyPlistBytes extracts a <data> entry from a binary plist by converting
// it with plutil to XML (macOS-only, which this app already is).
func legacyPlistBytes(key string) ([]byte, error) {
	out, err := exec.Command("plutil", "-convert", "xml1", "-o", "-", legacyDefaultsPath()).Output()
	if err != nil {
		return nil, err
	}
	re := regexp.MustCompile(`(?s)<key>` + regexp.QuoteMeta(key) + `</key>\s*<data>(.*?)</data>`)
	m := re.FindSubmatch(out)
	if m == nil {
		return nil, fmt.Errorf("key %s not found", key)
	}
	raw := strings.Join(strings.Fields(string(m[1])), "")
	return base64.StdEncoding.DecodeString(raw)
}

func legacyConfig() (Config, bool) {
	data, err := legacyPlistBytes("me.fin.bark.macos.configuration")
	if err != nil {
		return Config{}, false
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil || strings.TrimSpace(cfg.ServerURL) == "" {
		return Config{}, false
	}
	return cfg, true
}

func legacyHistory() ([]Record, bool) {
	data, err := legacyPlistBytes("me.fin.bark.macos.notificationHistory")
	if err != nil {
		return nil, false
	}
	var rs []Record
	if err := json.Unmarshal(data, &rs); err != nil {
		return nil, false
	}
	return rs, true
}
