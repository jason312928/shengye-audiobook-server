package asr

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLocalDispatcherAssignsConcreteModel(t *testing.T) {
	var got struct {
		Model     string `json:"model"`
		ModelKind string `json:"model_kind"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"text": "hello", "language": "en", "model": got.Model, "inference_seconds": 0.1,
		})
	}))
	defer server.Close()

	dispatcher := NewLocalDispatcher(server.URL, time.Second, "models/small-v2", "models/medium-v3")
	result, err := dispatcher.Transcribe([]byte("audio"), "en", "medium")
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "models/medium-v3" || got.ModelKind != "medium" {
		t.Fatalf("unexpected inference assignment: %+v", got)
	}
	if result.Model != "models/medium-v3" {
		t.Fatalf("response model = %q", result.Model)
	}
}
