package tts

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.uber.org/zap"
)

func TestLocalDispatcherAssignsPresetModel(t *testing.T) {
	var got struct {
		Model     string `json:"model"`
		VoiceMode string `json:"voice_mode"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"audio_b64":          base64.StdEncoding.EncodeToString([]byte("audio")),
			"sample_rate":        24000,
			"generation_seconds": 0.1,
			"model":              got.Model,
		})
	}))
	defer server.Close()

	dispatcher := NewLocalDispatcher(server.URL, time.Second, zap.NewNop())
	result, err := dispatcher.Render(Request{
		Text: "hello", VoiceMode: "preset", Speaker: "Vivian", ModelPreset: "models/preset-v2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "models/preset-v2" || got.VoiceMode != "preset" {
		t.Fatalf("unexpected inference assignment: %+v", got)
	}
	if result.Validation["tts_model"] != "models/preset-v2" {
		t.Fatalf("validation model = %v", result.Validation["tts_model"])
	}
}
