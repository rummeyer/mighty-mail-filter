package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// The other providers — OpenAI, OpenRouter, Hugging Face — by the chat completions API they
// share. The answer is asked as JSON to the schema; a provider (or the model behind it) that
// refuses a schema is asked again in plain JSON mode, the schema in the prompt, and the answer
// checked as it is decoded.

// compat is a provider by the OpenAI-compatible API.
type compat struct {
	base, key, provider string
	client              *http.Client
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	ResponseFormat map[string]any  `json:"response_format,omitempty"`
	Usage          map[string]bool `json:"usage,omitempty"` // OpenRouter: the cost said with the answer
}

type chatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content string `json:"content"`
			Refusal string `json:"refusal"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int      `json:"prompt_tokens"`
		CompletionTokens int      `json:"completion_tokens"`
		Cost             *float64 `json:"cost"` // OpenRouter, in US dollars
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// errSchema is a provider refusing the response format.
var errSchema = errors.New("response format refused")

// ask asks the provider, the answer decoded into out; what it cost is added to the meter.
func (c *compat) ask(ctx context.Context, model, system, user string, schema map[string]any, out any) error {
	format := map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "answer", "schema": schema, "strict": true}}
	text, err := c.call(ctx, model, system, user, format)
	if errors.Is(err, errSchema) {
		// No schemas here: JSON mode, the schema said in words.
		s, _ := json.Marshal(schema)
		system += "\n\nAnswer with one JSON object only, nothing around it, to this JSON schema:\n" + string(s)
		text, err = c.call(ctx, model, system, user, map[string]any{"type": "json_object"})
	}
	if err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(strings.TrimPrefix(text, "```json"), "```")
	text = strings.TrimSuffix(strings.TrimSpace(text), "```")
	if err := json.Unmarshal([]byte(text), out); err != nil {
		return fmt.Errorf("the AI's answer was not as asked: %w", err)
	}
	return nil
}

// call is one request; its answer's text.
func (c *compat) call(ctx context.Context, model, system, user string, format map[string]any) (string, error) {
	req := chatRequest{Model: model, Messages: []chatMessage{{"system", system}, {"user", user}}, ResponseFormat: format}
	if c.provider == "openrouter" {
		req.Usage = map[string]bool{"include": true}
	}
	body, _ := json.Marshal(req)
	var resp chatResponse
	for try := 0; ; try++ {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/chat/completions", bytes.NewReader(body))
		if err != nil {
			return "", err
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+c.key)
		res, err := c.client.Do(r)
		if err != nil {
			return "", err
		}
		data, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		res.Body.Close()
		_ = json.Unmarshal(data, &resp)
		switch {
		case res.StatusCode == 401 || res.StatusCode == 403:
			return "", fmt.Errorf("the %s key was refused — check it under Settings", c.name())
		case (res.StatusCode == 429 || res.StatusCode >= 500) && try < 3:
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(time.Duration(2<<try) * time.Second):
			}
			continue
		case res.StatusCode == 429:
			return "", fmt.Errorf("%s is rate limiting — try again in a minute", c.name())
		case (res.StatusCode == 400 || res.StatusCode == 422) && format["type"] == "json_schema":
			return "", errSchema
		case res.StatusCode != 200:
			msg := strings.TrimSpace(string(data))
			if resp.Error != nil && resp.Error.Message != "" {
				msg = resp.Error.Message
			}
			if len(msg) > 300 {
				msg = msg[:300]
			}
			return "", fmt.Errorf("%s: HTTP %d: %s", c.name(), res.StatusCode, msg)
		}
		break
	}
	if resp.Usage.Cost != nil {
		Spending.AddDollars(*resp.Usage.Cost)
	} else {
		Spending.AddTokens(model, resp.Usage.PromptTokens, resp.Usage.CompletionTokens)
	}
	if len(resp.Choices) == 0 {
		return "", errors.New("the AI gave no answer")
	}
	ch := resp.Choices[0]
	switch {
	case ch.Message.Refusal != "":
		return "", errors.New("the AI declined this request")
	case ch.FinishReason == "length":
		return "", errors.New("the AI's answer was cut off — ask about fewer mails")
	}
	return ch.Message.Content, nil
}

func (c *compat) name() string {
	switch c.provider {
	case "openai":
		return "OpenAI"
	case "openrouter":
		return "OpenRouter"
	case "huggingface":
		return "Hugging Face"
	}
	return c.provider
}
