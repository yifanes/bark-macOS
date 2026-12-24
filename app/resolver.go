package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// normalizeValue mirrors the Swift implementation: keys lower-cased,
// numbers/bools converted to strings, nested objects pretty-printed.
func normalizeValue(v any) (any, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case json.Number:
		if b, err := t.Int64(); err == nil {
			return strconv.FormatInt(b, 10), true
		}
		if f, err := t.Float64(); err == nil {
			return strconv.FormatFloat(f, 'f', -1, 64), true
		}
		return t.String(), true
	case bool:
		return t, true
	case map[string]any:
		s, err := marshalPretty(t)
		if err != nil {
			return "", false
		}
		return s, true
	case []any:
		parts := make([]string, len(t))
		for i, e := range t {
			parts[i] = fmt.Sprintf("%v", e)
		}
		return strings.Join(parts, ","), true
	case nil:
		return nil, false
	default:
		return fmt.Sprintf("%v", t), true
	}
}

func normalizeDictionary(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		if nv, ok := normalizeValue(v); ok {
			out[strings.ToLower(k)] = nv
		}
	}
	return out
}

func strVal(payload map[string]any, key string) string {
	v, ok := payload[strings.ToLower(key)]
	if !ok {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprintf("%v", t)
	}
}

func optStr(payload map[string]any, key string) *string {
	s := strings.TrimSpace(strVal(payload, key))
	if s == "" {
		return nil
	}
	return &s
}

func boolVal(payload map[string]any, key string) bool {
	v, ok := payload[strings.ToLower(key)]
	if !ok {
		return false
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "1", "true", "yes", "y", "on":
			return true
		}
	}
	return false
}

func renderMarkdown(md string) string {
	// Minimal markdown stripping, matching Swift's AttributedString fallback
	// in spirit: drop emphasis markers and collapse blank lines.
	s := md
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	s = strings.ReplaceAll(s, "*", "")
	s = strings.ReplaceAll(s, "`", "")
	s = strings.ReplaceAll(s, "# ", "")
	s = strings.ReplaceAll(s, "## ", "")
	s = strings.ReplaceAll(s, "### ", "")
	for strings.Contains(s, "\n\n") {
		s = strings.ReplaceAll(s, "\n\n", "\n")
	}
	return strings.TrimSpace(s)
}

func levelFromPayload(payload map[string]any) string {
	switch strings.ToLower(strVal(payload, "level")) {
	case "critical":
		return "critical"
	case "passive":
		return "passive"
	case "timesensitive":
		return "timeSensitive"
	default:
		return "active"
	}
}

func volumeFromPayload(payload map[string]any) *float64 {
	s := strings.TrimSpace(strVal(payload, "volume"))
	if s == "" {
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	if f <= 1 {
		f = clamp(f, 0, 1)
	} else {
		f = clamp(f/10, 0, 1)
	}
	return &f
}

type payloadResolver struct{ enc EncryptionConfig }

func (r payloadResolver) resolve(raw map[string]any, eventID *string, receivedAt time.Time) (Resolved, error) {
	rawText, _ := marshalPretty(raw)
	normalized := normalizeDictionary(raw)
	effective, err := r.decryptIfNeeded(normalized)
	if err != nil {
		return Resolved{}, err
	}
	if receivedAt.IsZero() {
		receivedAt = time.Now()
	}
	md := strings.TrimSpace(strVal(effective, "markdown"))
	var body, bodyType string
	if md != "" {
		body, bodyType = renderMarkdown(md), "markdown"
	} else {
		body, bodyType = strVal(effective, "body"), "plainText"
	}
	rid := optStr(effective, "id")
	var eid *string
	if eventID != nil && *eventID != "" {
		eid = eventID
	}
	res := Resolved{
		EventID: eid, RemoteID: rid,
		Title: strVal(effective, "title"), Subtitle: strVal(effective, "subtitle"),
		Body: body, BodyType: bodyType,
		Group: optStr(effective, "group"), URL: optStr(effective, "url"),
		IconURL: optStr(effective, "icon"), ImageURL: optStr(effective, "image"),
		CopyText: optStr(effective, "copy"),
		Level:    levelFromPayload(effective), Volume: volumeFromPayload(effective),
		IsCall:     boolVal(effective, "call"),
		IsAutoCopy: boolVal(effective, "autocopy") || boolVal(effective, "automaticallycopy"),
		IsArchive:  true, IsDeleteCmd: boolVal(effective, "delete"),
		RawPayload: rawText, ReceivedAt: receivedAt,
	}
	if v, ok := effective["isarchive"]; ok {
		if b, ok := v.(bool); ok {
			res.IsArchive = b
		} else if s, ok := v.(string); ok {
			switch strings.ToLower(strings.TrimSpace(s)) {
			case "1", "true", "yes", "y", "on":
				res.IsArchive = true
			default:
				res.IsArchive = false
			}
		}
	}
	if sn := optStr(effective, "sound"); sn != nil {
		n := normalizeSoundName(*sn)
		if n != "" {
			res.SoundName = &n
		}
	}
	return res, nil
}

func (r payloadResolver) decryptIfNeeded(payload map[string]any) (map[string]any, error) {
	ct := strings.TrimSpace(strVal(payload, "ciphertext"))
	if ct == "" {
		return payload, nil
	}
	if !r.enc.isConfigured() {
		return nil, errMsg("收到 ciphertext，但当前未配置加密 key。")
	}
	dec, err := r.decrypt(ct, strVal(payload, "iv"))
	if err != nil {
		return nil, err
	}
	return normalizeDictionary(dec), nil
}

func (r payloadResolver) decrypt(ciphertext, overrideIV string) (map[string]any, error) {
	key := r.enc.Key
	if len(key) != r.enc.keyLength() {
		return nil, errMsg("加密 key 长度不正确，%s 需要 %d 个字符。", r.enc.Algorithm, r.enc.keyLength())
	}
	iv := ""
	switch r.enc.Mode {
	case "CBC":
		iv = firstNonEmpty(overrideIV, r.enc.IV)
		if len(iv) != 16 {
			return nil, errMsg("CBC 模式需要 16 个字符的 IV。")
		}
	case "GCM":
		iv = firstNonEmpty(overrideIV, r.enc.IV)
		if len(iv) != 12 {
			return nil, errMsg("GCM 模式需要 12 个字符的 IV。")
		}
	}
	raw, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return nil, errMsg("ciphertext 不是合法的 base64。")
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return nil, errMsg("创建 AES 失败: %v", err)
	}
	var plain []byte
	switch r.enc.Mode {
	case "CBC":
		if len(raw)%aes.BlockSize != 0 {
			return nil, errMsg("ciphertext 长度不是 AES 块大小的倍数。")
		}
		mode := cipher.NewCBCDecrypter(block, []byte(iv))
		plain = make([]byte, len(raw))
		mode.CryptBlocks(plain, raw)
		plain, err = pkcs7Unpad(plain)
		if err != nil {
			return nil, err
		}
	case "ECB":
		if len(raw)%aes.BlockSize != 0 {
			return nil, errMsg("ciphertext 长度不是 AES 块大小的倍数。")
		}
		plain = make([]byte, len(raw))
		for i := 0; i < len(raw); i += aes.BlockSize {
			block.Decrypt(plain[i:i+aes.BlockSize], raw[i:i+aes.BlockSize])
		}
		plain, err = pkcs7Unpad(plain)
		if err != nil {
			return nil, err
		}
	case "GCM":
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return nil, errMsg("创建 GCM 失败: %v", err)
		}
		plain, err = aead.Open(nil, []byte(iv), raw, nil)
		if err != nil {
			return nil, errMsg("GCM 解密失败: %v", err)
		}
	default:
		return nil, errMsg("不支持的加密模式: %s", r.enc.Mode)
	}
	var out map[string]any
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		return nil, errMsg("ciphertext 解密结果不是有效 JSON。")
	}
	if out == nil {
		return nil, errMsg("ciphertext 解密结果不是有效 JSON。")
	}
	return out, nil
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a)
	}
	return strings.TrimSpace(b)
}

func pkcs7Unpad(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errMsg("解密后数据为空。")
	}
	n := int(b[len(b)-1])
	if n == 0 || n > aes.BlockSize || n > len(b) {
		return nil, errMsg("解密后填充无效。")
	}
	for _, c := range b[len(b)-n:] {
		if int(c) != n {
			return nil, errMsg("解密后填充无效。")
		}
	}
	return b[:len(b)-n], nil
}

// sortedKeysJSON mirrors Swift's sortedKeys pretty printing for rawPayload
// stability (not strictly required, but keeps exported history diff-friendly).
func sortedKeysJSON(m map[string]any) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	_ = keys
	s, _ := marshalPretty(m)
	return s
}
