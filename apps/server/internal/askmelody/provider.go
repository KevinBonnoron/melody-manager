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
	BaseURL  string `json:"baseUrl"`
	Model    string `json:"model"`
	APIKey   string `json:"apiKey"`
	Revision string `json:"revision"`
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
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

func (cfg Config) Test(ctx context.Context) error {
	_, err := cfg.complete(ctx, []message{
		{Role: "system", Content: instructions},
		{Role: "user", Content: "Recommend two jazz artists for a quiet evening."},
	})
	return err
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

var errSchemaUnsupported = errors.New("provider rejected response format")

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
	if res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusUnprocessableEntity {
		data, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		reason := strings.ToLower(string(data))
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

func (cfg Config) complete(ctx context.Context, messages []message) (*answer, error) {
	var completion struct {
		Choices []struct {
			Message      message `json:"message"`
			FinishReason string  `json:"finish_reason"`
		} `json:"choices"`
	}
	send := func(format json.RawMessage) error {
		payload, err := json.Marshal(map[string]any{
			"model":           cfg.Model,
			"messages":        messages,
			"response_format": format,
		})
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
	content := strings.TrimSpace(choice.Message.Content)
	if content == "" {
		return nil, errors.New("empty model output")
	}
	if strings.HasPrefix(content, "```") && strings.HasSuffix(content, "```") {
		header, body, _ := strings.Cut(strings.TrimSuffix(content, "```"), "\n")
		if lang := strings.TrimSpace(header); lang == "```" || strings.EqualFold(lang, "```json") {
			content = strings.TrimSpace(body)
		}
	}
	var output struct {
		answer
		Block
	}
	if err := json.Unmarshal([]byte(content), &output); err != nil {
		return nil, errors.New("model output is not a JSON object")
	}
	if output.Blocks == nil && output.Type != "" {
		output.Blocks = []Block{output.Block}
	}
	if !output.valid() {
		return nil, errors.New("model output violates the Ask Melody block schema")
	}
	return &output.answer, nil
}
