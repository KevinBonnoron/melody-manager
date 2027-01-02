package askmelody

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	BaseURL     string `json:"baseUrl"`
	Model       string `json:"model"`
	APIKey      string `json:"apiKey"`
	Revision    string `json:"revision"`
	Disabled    bool   `json:"disabled,omitempty"`
	NativeTools *bool  `json:"nativeTools,omitempty"`
}

type message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

func ConnectOpenRouter(ctx context.Context, code, verifier string) (Config, error) {
	cfg := Config{BaseURL: "https://openrouter.ai/api/v1", Model: "openrouter/auto"}
	body, err := json.Marshal(map[string]string{"code": code, "code_verifier": verifier, "code_challenge_method": "S256"})
	if err != nil {
		return Config{}, err
	}
	var result struct{ Key string }
	if err := cfg.request(ctx, http.MethodPost, "/auth/keys", bytes.NewReader(body), 16<<10, &result); err != nil {
		return Config{}, err
	}
	cfg.APIKey = strings.TrimSpace(result.Key)
	if cfg.APIKey == "" {
		return Config{}, errors.New("missing OpenRouter key")
	}
	return cfg, nil
}

func (cfg Config) Models(ctx context.Context) ([]string, error) {
	var result struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := cfg.request(ctx, http.MethodGet, "/models", nil, 2<<20, &result); err != nil {
		return nil, err
	}
	if result.Data == nil {
		return nil, errors.New("invalid model list")
	}
	models := make([]string, 0, len(result.Data))
	for _, item := range result.Data {
		if id := strings.TrimSpace(item.ID); id != "" {
			models = append(models, id)
		}
	}
	slices.Sort(models)
	return slices.Compact(models), nil
}

func readJSON(r io.Reader, limit int64, dst any) error {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		return errors.New("Ask Melody JSON too large")
	}
	return json.Unmarshal(data, dst)
}

var client = &http.Client{
	Timeout: 45 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type Block struct {
	Type  string         `json:"type"`
	Props map[string]any `json:"props"`
}

type answer struct {
	Blocks []Block `json:"blocks"`
}

type reply struct {
	answer
	SearchLibrary libraryQuery `json:"searchLibrary"`
}

var ErrBusy = errors.New("provider rate limit reached")
var errSchemaUnsupported = errors.New("provider rejected response format")
var errToolsUnsupported = errors.New("provider rejected function calling")

func (cfg Config) request(ctx context.Context, method, path string, body io.Reader, limit int64, dst any) error {
	req, err := http.NewRequestWithContext(ctx, method, cfg.BaseURL+path, body)
	if err != nil {
		return errors.New("invalid request URL")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return errors.New("provider timeout")
		}
		return errors.New("provider unreachable")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		return ErrBusy
	}
	if res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusUnprocessableEntity || res.StatusCode == http.StatusNotFound {
		data, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		reason := strings.ToLower(string(data))
		if strings.Contains(reason, "tool") || strings.Contains(reason, "function calling") {
			return errToolsUnsupported
		}
		if strings.Contains(reason, "json_schema") || strings.Contains(reason, "response_format") {
			return errSchemaUnsupported
		}
	}
	if res.StatusCode != http.StatusOK {
		return errors.New("provider HTTP " + strconv.Itoa(res.StatusCode))
	}
	if err := readJSON(res.Body, limit, dst); err != nil {
		return errors.New("invalid or oversized provider response")
	}
	return nil
}

func (cfg Config) complete(ctx context.Context, messages []message, format json.RawMessage, tool *function) (*message, error) {
	var completion struct {
		Choices []struct {
			Message      message `json:"message"`
			FinishReason string  `json:"finish_reason"`
		} `json:"choices"`
	}
	send := func(format json.RawMessage) error {
		request := map[string]any{"model": cfg.Model, "messages": messages, "response_format": format, "max_tokens": 2048}
		if tool != nil {
			request["tools"] = []map[string]any{{"type": "function", "function": tool}}
		}
		payload, err := json.Marshal(request)
		if err != nil {
			return errors.New("could not encode chat request")
		}
		return cfg.request(ctx, http.MethodPost, "/chat/completions", bytes.NewReader(payload), 128<<10, &completion)
	}
	err := send(format)
	if errors.Is(err, errSchemaUnsupported) {
		err = send(json.RawMessage(`{"type":"json_object"}`))
	}
	if err != nil {
		return nil, err
	}
	if len(completion.Choices) == 0 {
		return nil, errors.New("no completion choices")
	}
	choice := completion.Choices[0]
	if choice.FinishReason == "length" {
		return nil, errors.New("model output truncated")
	}
	if len(choice.Message.ToolCalls) != 0 {
		if tool == nil {
			return nil, errors.New("unexpected tool call")
		}
	} else if choice.FinishReason == "tool_calls" || strings.TrimSpace(choice.Message.Content) == "" {
		return nil, errors.New("missing provider message")
	}
	return &choice.Message, nil
}

var (
	errReplyJSON   = errors.New("model output is not a JSON object")
	errReplySchema = errors.New("model output violates the Ask Melody block schema")
)

func decodeReply(content string, controls *playerControls, canSearch bool) (*reply, error) {
	content = strings.TrimSpace(content)
	if strings.HasPrefix(content, "```") && strings.HasSuffix(content, "```") {
		header, body, _ := strings.Cut(strings.TrimSuffix(content, "```"), "\n")
		if lang := strings.TrimSpace(header); lang == "```" || strings.EqualFold(lang, "```json") {
			content = strings.TrimSpace(body)
		}
	}
	var output struct {
		reply
		Block
	}
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&output); err != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, errReplyJSON
	}
	if output.SearchLibrary != nil {
		if !canSearch || !output.SearchLibrary.valid() || output.Blocks != nil || output.Type != "" || output.Props != nil {
			return nil, errors.New("invalid or unexpected library search")
		}
	} else {
		if output.Blocks == nil && output.Type != "" {
			output.Blocks = []Block{output.Block}
		}
		if len(output.Blocks) <= 4 && slices.ContainsFunc(output.Blocks, func(b Block) bool { return b.Type != "Text" && b.Type != "Theme" }) {
			output.Blocks = slices.DeleteFunc(output.Blocks, func(b Block) bool { return b.Type == "Theme" })
		}
		if !output.valid(controls) {
			return nil, errReplySchema
		}
	}
	return &output.reply, nil
}
