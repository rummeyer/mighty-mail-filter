package filter

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mighty-mail-filter/internal/config"
	"mighty-mail-filter/internal/store"
)

// fakeAPI answers the Messages API with the given text, and keeps the requests.
func fakeAPI(t *testing.T, answer string) *[]map[string]any {
	var requests []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req map[string]any
		json.Unmarshal(body, &req)
		requests = append(requests, req)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_1", "type": "message", "role": "assistant", "model": req["model"],
			"content":     []map[string]any{{"type": "text", "text": answer}},
			"stop_reason": "end_turn", "usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
		})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)
	return &requests
}

func TestQueryWithoutCriteria(t *testing.T) {
	fakeAPI(t, `{"action":"delete","accounts":[],"folders":[],"since":"","before":"2026-01-01","from":"amazon","subject":"","categories":[],"spam":"any","coupon":"any","criteria":"","summary":"Amazon mails before 2026"}`)
	dir := t.TempDir()
	cfg := &config.ConfigFile{Path: dir + "/config.yaml"}
	cfg.Change(func(c *config.Config) error { c.Anthropic.APIKey = "test"; return nil })
	st, _ := store.OpenStore(dir)
	st.Add([]*store.Mail{
		{ID: "a", From: "Amazon", FromAddr: "x@amazon.de", Date: time.Date(2025, 5, 1, 0, 0, 0, 0, time.Local)},
		{ID: "b", From: "Amazon", FromAddr: "x@amazon.de", Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.Local)},
		{ID: "c", From: "Zalando", FromAddr: "x@zalando.de", Date: time.Date(2025, 5, 1, 0, 0, 0, 0, time.Local)},
	})
	f := &Filter{Cfg: cfg, Store: st}
	var events []QueryEvent
	if err := f.Query(context.Background(), "delete amazon mails before 2026", "", func(e QueryEvent) { events = append(events, e) }); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range events {
		if e.Type == "match" {
			ids = append(ids, e.Mail.ID)
		}
	}
	if strings.Join(ids, ",") != "a" || events[0].Type != "plan" || events[len(events)-1].Type != "done" {
		t.Errorf("events: %+v", events)
	}
}
