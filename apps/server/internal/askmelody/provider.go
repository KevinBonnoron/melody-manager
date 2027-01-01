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

func (cfg Config) Test(ctx context.Context) error {
	_, err := cfg.complete(ctx, []message{
		{Role: "system", Content: webControls.instructions},
		{Role: "user", Content: "Recommend two jazz artists for a quiet evening."},
	}, libraryPrivate, webControls)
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

type reply struct {
	*answer
	SearchLibrary        *libraryQuery `json:"searchLibrary,omitempty"`
	RequestLibraryAccess *bool         `json:"requestLibraryAccess,omitempty"`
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

func (cfg Config) complete(ctx context.Context, messages []message, mode libraryMode, controls *playerControls) (*reply, error) {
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
	err := send(controls.formats[mode])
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
		SearchLibrary        libraryQuery `json:"searchLibrary"`
		RequestLibraryAccess bool         `json:"requestLibraryAccess"`
	}
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&output); err != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("model output is not a JSON object")
	}
	if output.RequestLibraryAccess {
		if mode != libraryAsk || output.SearchLibrary != nil || output.Blocks != nil || output.Type != "" {
			return nil, errors.New("invalid library access request")
		}
		return &reply{RequestLibraryAccess: &output.RequestLibraryAccess}, nil
	}
	if output.SearchLibrary != nil {
		if mode != librarySearch || !output.SearchLibrary.valid() || output.Blocks != nil || output.Type != "" {
			return nil, errors.New("invalid or unauthorized library search")
		}
		return &reply{SearchLibrary: &output.SearchLibrary}, nil
	}
	if output.Blocks == nil && output.Type != "" {
		output.Blocks = []Block{output.Block}
	}
	if !output.valid(controls) {
		return nil, errors.New("model output violates the Ask Melody block schema")
	}
	return &reply{answer: &output.answer}, nil
}
