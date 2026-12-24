package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type apiError struct {
	Status int
	Msg    string
}

func (e *apiError) Error() string { return e.Msg }

func badRequest(msg string) *apiError { return &apiError{Status: 400, Msg: msg} }

type barkClient struct {
	client *http.Client
}

func newBarkClient() *barkClient {
	return &barkClient{client: &http.Client{Timeout: 15 * time.Second}}
}

func (c *barkClient) base(cfg Config) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(cfg.ServerURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, badRequest("服务端地址无效，请输入完整 URL。")
	}
	return u, nil
}

func joinURL(base *url.URL, path string) *url.URL {
	u := *base
	u.Path = strings.TrimSuffix(u.Path, "/") + "/" + strings.TrimPrefix(path, "/")
	u.RawQuery = ""
	return &u
}

func decodeJSON(data []byte, v any) error {
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return err
	}
	return nil
}

func (c *barkClient) do(req *http.Request) ([]byte, error) {
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, &apiError{Status: 502, Msg: "无法连接服务器：" + friendlyNetErr(err)}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, &apiError{Status: 502, Msg: "读取服务器响应失败"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(body))
		var e struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &e) == nil && strings.TrimSpace(e.Message) != "" {
			msg = e.Message
		}
		return nil, &apiError{Status: resp.StatusCode, Msg: fmt.Sprintf("请求失败，HTTP %d: %s", resp.StatusCode, msg)}
	}
	return body, nil
}

type apiResponse[T any] struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	Data      *T     `json:"data,omitempty"`
	Timestamp *int64 `json:"timestamp,omitempty"`
}

func (c *barkClient) ping(cfg Config) (string, error) {
	base, err := c.base(cfg)
	if err != nil {
		return "", err
	}
	req, _ := http.NewRequest(http.MethodGet, joinURL(base, "/ping").String(), nil)
	data, err := c.do(req)
	if err != nil {
		return "", err
	}
	var r apiResponse[json.RawMessage]
	if err := decodeJSON(data, &r); err != nil {
		return "", badRequest("服务端响应格式无法识别。")
	}
	if r.Code != 200 {
		return "", badRequest(r.Message)
	}
	return r.Message, nil
}

func (c *barkClient) info(cfg Config) (ServerInfo, error) {
	var info ServerInfo
	base, err := c.base(cfg)
	if err != nil {
		return info, err
	}
	req, _ := http.NewRequest(http.MethodGet, joinURL(base, "/info").String(), nil)
	data, err := c.do(req)
	if err != nil {
		return info, err
	}
	if err := decodeJSON(data, &info); err != nil {
		return info, badRequest("服务端响应格式无法识别。")
	}
	return info, nil
}

type registerRequest struct {
	DeviceKey   *string `json:"device_key,omitempty"`
	DeviceToken *string `json:"device_token,omitempty"`
	Platform    string  `json:"platform"`
	AppID       string  `json:"app_id"`
	ProviderID  string  `json:"provider_id"`
	Topic       string  `json:"topic"`
}

func (c *barkClient) register(cfg Config) (RegistrationData, error) {
	var out RegistrationData
	base, err := c.base(cfg)
	if err != nil {
		return out, err
	}
	payload := registerRequest{Platform: "macos", AppID: cfg.AppID, ProviderID: cfg.ProviderID, Topic: cfg.Topic}
	if strings.TrimSpace(cfg.DeviceKey) != "" {
		payload.DeviceKey = &cfg.DeviceKey
	}
	body, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, joinURL(base, "/register").String(), strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	data, err := c.do(req)
	if err != nil {
		return out, err
	}
	var r apiResponse[RegistrationData]
	if err := decodeJSON(data, &r); err != nil {
		return out, badRequest("服务端响应格式无法识别。")
	}
	if r.Code != 200 || r.Data == nil {
		return out, badRequest(r.Message)
	}
	return *r.Data, nil
}

type SSEMessage struct {
	ID    *string
	Event string
	Data  string
}

// parseSSELine mirrors BarkSSEParser.consume.
func parseSSELine(line string, state *sseState) *SSEMessage {
	if line == "" {
		if len(state.dataLines) == 0 {
			state.reset()
			return nil
		}
		m := SSEMessage{ID: state.id, Event: state.event, Data: strings.Join(state.dataLines, "\n")}
		state.reset()
		return &m
	}
	if strings.HasPrefix(line, ":") {
		return nil
	}
	field, val, _ := strings.Cut(line, ":")
	if strings.HasPrefix(val, " ") {
		val = val[1:]
	}
	switch field {
	case "id":
		state.id = &val
	case "event":
		if val != "" {
			state.event = val
		}
	case "data":
		state.dataLines = append(state.dataLines, val)
	}
	return nil
}

type sseState struct {
	id        *string
	event     string
	dataLines []string
}

func (s *sseState) reset() {
	s.id = nil
	s.event = "message"
	s.dataLines = nil
}

func newSSEState() *sseState { return &sseState{event: "message"} }

// consumeEvents streams GET /events/{deviceKey} and invokes onMessage per event.
// The returned error is nil only on cancellation; otherwise it is retryable.
func (c *barkClient) consumeEvents(ctx context.Context, cfg Config, onMessage func(SSEMessage)) error {
	if strings.TrimSpace(cfg.DeviceKey) == "" {
		return errMissingDeviceKey
	}
	if strings.TrimSpace(cfg.StreamToken) == "" {
		return errMissingToken
	}
	base, err := c.base(cfg)
	if err != nil {
		return err
	}
	u := joinURL(base, "/events/"+url.PathEscape(cfg.DeviceKey))
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+cfg.StreamToken)
	if strings.TrimSpace(cfg.LastEventID) != "" {
		req.Header.Set("Last-Event-ID", cfg.LastEventID)
	}
	// SSE is a long-lived stream: use a client with no overall timeout, only
	// a dial/response-header timeout. The shared 15s client would kill every
	// healthy connection after 15s and cause constant reconnects.
	sseClient := &http.Client{
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 15 * time.Second}).DialContext,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
		},
	}
	resp, err := sseClient.Do(req)
	if err != nil {
		return &apiError{Status: 502, Msg: "无法连接服务器：" + friendlyNetErr(err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &apiError{Status: resp.StatusCode, Msg: fmt.Sprintf("事件流请求失败，HTTP %d", resp.StatusCode)}
	}
	br := bufio.NewReader(resp.Body)
	state := newSSEState()
	for {
		line, err := br.ReadString('\n')
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if msg := parseSSELine(line, state); msg != nil {
			onMessage(*msg)
		}
		if err != nil {
			if err == io.EOF {
				return errMsg("事件流连接已关闭")
			}
			return err
		}
	}
}

func friendlyNetErr(err error) string {
	msg := err.Error()
	for _, sub := range []string{"connection refused", "no such host", "i/o timeout", "EOF"} {
		if strings.Contains(msg, sub) {
			return msg
		}
	}
	return msg
}
