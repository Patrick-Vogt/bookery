package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"bookery/internal/ai"
	"bookery/internal/store"
)

// fakeProviders imitates the two APIs closely enough for the real clients.
func fakeProviders(t *testing.T, calls *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		isAnthropic := r.Header.Get("anthropic-version") != ""
		key := r.Header.Get("x-api-key") + strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if key != "ant-key" && key != "oai-key" {
			w.WriteHeader(401)
			io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"bad key"}}`)
			return
		}
		answer := "A fine story."
		if strings.Contains(string(body), "Obscure") {
			answer = "UNKNOWN"
		}
		if r.Method == "POST" {
			*calls = append(*calls, string(body))
		}
		text, _ := json.Marshal(answer)
		switch {
		case r.URL.Path == "/v1/models" && isAnthropic:
			io.WriteString(w, `{"data":[{"id":"claude-test","display_name":"Claude Test","type":"model","created_at":"2026-01-01T00:00:00Z"}],"has_more":false,"first_id":"claude-test","last_id":"claude-test"}`)
		case r.URL.Path == "/v1/models":
			io.WriteString(w, `{"data":[{"id":"gpt-old","created":1},{"id":"gpt-new","created":3},{"id":"gpt-gone","created":2,"shutdown_date":"2020-01-01"},{"id":"text-embedding-9","created":4}]}`)
		case r.URL.Path == "/v1/messages":
			io.WriteString(w, `{"id":"m","type":"message","role":"assistant","model":"claude-test","stop_reason":"end_turn","content":[{"type":"text","text":`+string(text)+`}],"usage":{"input_tokens":1,"output_tokens":1}}`)
		case r.URL.Path == "/v1/responses":
			io.WriteString(w, `{"status":"completed","output":[{"type":"reasoning"},{"type":"message","content":[{"type":"output_text","text":`+string(text)+`}]}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestSynopsis(t *testing.T) {
	var calls []string
	fake := fakeProviders(t, &calls)
	defer fake.Close()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app, err := New(context.Background(), db, Config{DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	app.ai = ai.Client{AnthropicURL: fake.URL, OpenAIURL: fake.URL}
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()
	client := func() testClient {
		jar, _ := cookiejar.New(nil)
		return testClient{t, srv.URL, &http.Client{Jar: jar}}
	}
	admin, member := client(), client()
	admin.json("POST", "/api/setup", `{"name":"A","email":"a@example.test","password":"password-1"}`, 201, nil)
	admin.json("POST", "/api/users", `{"name":"B","email":"b@example.test","password":"password-2","role":"member"}`, 201, nil)
	member.json("POST", "/api/login", `{"email":"b@example.test","password":"password-2"}`, 200, nil)
	admin.upload("x.epub", testEPUB(t, "Known", "Someone"), 201, nil)
	admin.upload("y.epub", testEPUB(t, "Obscure", "Nobody"), 201, nil)

	member.json("POST", "/api/books/1/synopsis", "", 409, nil) // nothing set up
	member.json("GET", "/api/settings/ai", "", 403, nil)
	admin.json("POST", "/api/settings/ai/models", `{"provider":"anthropic","apiKey":"wrong"}`, 502, nil)

	for _, p := range []struct{ name, key, model, listed string }{
		{"anthropic", "ant-key", "claude-test", "claude-test"},
		{"openai", "oai-key", "gpt-new", "gpt-new,gpt-old"},
	} {
		var models []ai.Model
		admin.json("POST", "/api/settings/ai/models", `{"provider":"`+p.name+`","apiKey":"`+p.key+`"}`, 200, &models)
		ids := []string{}
		for _, m := range models {
			ids = append(ids, m.ID)
		}
		if got := strings.Join(ids, ","); got != p.listed {
			t.Fatalf("%s models: %s", p.name, got)
		}
		admin.json("PUT", "/api/settings/ai", `{"provider":"`+p.name+`","apiKey":"`+p.key+`","model":"made-up"}`, 400, nil)
		admin.json("PUT", "/api/settings/ai", `{"provider":"`+p.name+`","apiKey":"`+p.key+`","model":"`+p.model+`"}`, 200, nil)

		calls = nil
		var b book
		member.json("POST", "/api/books/1/synopsis", "", 200, &b)
		if b.Description != "A fine story." || len(calls) != 1 || !strings.Contains(calls[0], "Someone") {
			t.Fatalf("%s: %q, calls %v", p.name, b.Description, calls)
		}
		member.json("POST", "/api/books/2/synopsis", "", 422, nil)
		admin.json("GET", "/api/books/2", "", 200, &b)
		if b.Description != "A test" {
			t.Fatalf("unknown book was overwritten: %q", b.Description)
		}
	}

	var got map[string]any
	admin.json("GET", "/api/settings/ai", "", 200, &got)
	if got["apiKey"] != "" || got["keySet"] != true {
		t.Fatalf("key handling: %v", got)
	}
	// the OpenAI key must not be reused for Anthropic
	admin.json("POST", "/api/settings/ai/models", `{"provider":"anthropic"}`, 400, nil)

	// automatic synopses: only when asked, turned on, and nothing is there yet
	admin.json("PUT", "/api/settings/ai", `{"provider":"openai","model":"gpt-new","auto":true}`, 200, nil)
	calls = nil
	admin.upload("z.epub", testEPUB(t, "Third", "Someone"), 201, nil)
	if len(calls) != 0 {
		t.Fatalf("described without being asked: %v", calls)
	}
	admin.json("DELETE", "/api/settings/ai", "", 204, nil)
	admin.json("POST", "/api/books/1/synopsis", "", 409, nil)
}
