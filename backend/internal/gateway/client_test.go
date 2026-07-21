package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRenderAndExtract(t *testing.T) {
	body := Render(`{"text":"${text}"}`, Variables{"text": "line 1\n\"quoted\""})
	if body != `{"text":"line 1\n\"quoted\""}` {
		t.Fatalf("unexpected rendered body: %q", body)
	}
	raw := []byte(`{"choices":[{"text":"first"},{"text":"second"}]}`)
	if got := Extract(raw, "$.choices[1].text"); got != "second" {
		t.Fatalf("unexpected extracted value: %q", got)
	}
}

func TestTemplateClientCall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" || r.Header.Get("X-Test") != "yes" {
			t.Fatal("provider headers were not forwarded")
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"input":"hello"}` {
			t.Fatalf("unexpected request: %s", body)
		}
		_, _ = w.Write([]byte(`{"data":{"text":"ok"}}`))
	}))
	defer server.Close()

	client := NewTemplateClient(Config{
		URL: server.URL, APIKey: "secret", ExtraHeaders: "X-Test: yes",
		RequestTemplate: `{"input":"${text}"}`, ResponsePath: "$.data.text",
	})
	got, err := client.Call(Variables{"text": "hello"})
	if err != nil || got != "ok" {
		t.Fatalf("Call() = %q, %v", got, err)
	}
}
