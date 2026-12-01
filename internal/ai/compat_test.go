package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A provider by the chat completions API: the schema asked, the answer decoded, its tokens paid.
func TestCompatAsks(t *testing.T) {
	var got chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("%s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		json.NewDecoder(r.Body).Decode(&got)
		io.WriteString(w, `{"model":"gpt-5-mini","choices":[{"finish_reason":"stop","message":{"content":"{\"answer\":\"yes\"}"}}],"usage":{"prompt_tokens":1000000,"completion_tokens":0}}`)
	}))
	defer srv.Close()
	Spending = &Meter{path: t.TempDir() + "/usage.json"}
	defer func() { Spending = nil }()
	c := &compat{base: srv.URL + "/v1", key: "k", provider: "openai", client: srv.Client()}
	var out struct{ Answer string }
	if err := c.ask(context.Background(), "gpt-5-mini", "sys", "user", object(map[string]any{"answer": str}), &out); err != nil || out.Answer != "yes" {
		t.Fatalf("%v %+v", err, out)
	}
	if got.ResponseFormat["type"] != "json_schema" || got.Messages[0].Role != "system" || got.Usage != nil {
		t.Errorf("asked: %+v", got)
	}
	if d, n := Spending.Spent(); n != 1 || d < 0.249 || d > 0.251 {
		t.Errorf("paid %v for %d", d, n)
	}
}

// A provider refusing the schema is asked in JSON mode, the schema in the prompt; OpenRouter
// says what an answer cost.
func TestCompatFallsBackToJSONMode(t *testing.T) {
	var formats []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		json.NewDecoder(r.Body).Decode(&req)
		formats = append(formats, req.ResponseFormat["type"].(string))
		if req.ResponseFormat["type"] == "json_schema" {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"response_format json_schema is not supported"}}`)
			return
		}
		if !strings.Contains(req.Messages[0].Content, `"answer"`) || req.Usage == nil {
			t.Errorf("JSON mode without the schema or the cost: %+v", req)
		}
		io.WriteString(w, "{\"choices\":[{\"message\":{\"content\":\"```json\\n{\\\"answer\\\":\\\"ok\\\"}\\n```\"}}],\"usage\":{\"cost\":0.0123}}")
	}))
	defer srv.Close()
	Spending = &Meter{path: t.TempDir() + "/usage.json"}
	defer func() { Spending = nil }()
	c := &compat{base: srv.URL, key: "k", provider: "openrouter", client: srv.Client()}
	var out struct{ Answer string }
	if err := c.ask(context.Background(), "openai/gpt-5-mini", "sys", "user", object(map[string]any{"answer": str}), &out); err != nil || out.Answer != "ok" {
		t.Fatalf("%v %+v", err, out)
	}
	if strings.Join(formats, ",") != "json_schema,json_object" {
		t.Errorf("formats: %v", formats)
	}
	if d, _ := Spending.Spent(); d != 0.0123 {
		t.Errorf("cost: %v", d)
	}
}

// A refused key says so, with the provider's name.
func TestCompatKeyRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer srv.Close()
	c := &compat{base: srv.URL, key: "bad", provider: "huggingface", client: srv.Client()}
	var out any
	if err := c.ask(context.Background(), "m", "s", "u", object(map[string]any{}), &out); err == nil || !strings.Contains(err.Error(), "Hugging Face key was refused") {
		t.Errorf("%v", err)
	}
}

// The longest model name known decides the price: gpt-5-mini is not priced as another.
func TestPriceOfLongest(t *testing.T) {
	if p := PriceOf("gpt-5-mini-2026-08-07"); p.In != 0.25 {
		t.Errorf("%+v", p)
	}
	if p := PriceOf("unknown-model"); p.In != 8 {
		t.Errorf("unknown: %+v", p)
	}
}
