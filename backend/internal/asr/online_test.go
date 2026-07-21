package asr

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOpenAITranscribeUsesMultipartAPI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("authorization = %q", got)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		if got := r.FormValue("model"); got != "gpt-4o-transcribe" {
			t.Errorf("model = %q", got)
		}
		if got := r.FormValue("language"); got != "zh" {
			t.Errorf("language = %q", got)
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if header.Filename != "audio.flac" {
			t.Errorf("filename = %q", header.Filename)
		}
		raw, _ := io.ReadAll(file)
		if string(raw) != "fLaCtest" {
			t.Errorf("audio = %q", raw)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"text":"你好","language":"zh"}`)
	}))
	defer server.Close()

	dispatcher := NewOnlineDispatcher(OnlineOptions{
		APIURL: server.URL + "/v1", APIKey: "secret", APIModel: "gpt-4o-transcribe",
		Backend: "openai", Timeout: time.Second,
	})
	result, err := dispatcher.Transcribe([]byte("fLaCtest"), "zh-cn", "small")
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "你好" || result.Language != "zh" || result.Model != "gpt-4o-transcribe" {
		t.Fatalf("result = %#v", result)
	}
}

func TestDashScopeTranscribeUsesBase64DataURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/services/aigc/multimodal-generation/generation" {
			t.Errorf("path = %q", r.URL.Path)
		}
		var payload struct {
			Model string `json:"model"`
			Input struct {
				Messages []struct {
					Content []struct {
						Audio string `json:"audio"`
					} `json:"content"`
				} `json:"messages"`
			} `json:"input"`
			Parameters struct {
				ASROptions struct {
					Language string `json:"language"`
				} `json:"asr_options"`
			} `json:"parameters"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload.Model != "qwen3-asr-flash" {
			t.Errorf("model = %q", payload.Model)
		}
		if len(payload.Input.Messages) != 1 || len(payload.Input.Messages[0].Content) != 1 ||
			!strings.HasPrefix(payload.Input.Messages[0].Content[0].Audio, "data:audio/flac;base64,") {
			t.Errorf("audio payload = %#v", payload.Input.Messages)
		}
		if payload.Parameters.ASROptions.Language != "zh" {
			t.Errorf("language = %q", payload.Parameters.ASROptions.Language)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"output":{"choices":[{"message":{"content":[{"text":"你"},{"text":"好"}],"annotations":[{"language":"zh"}]}}]},
			"usage":{"seconds":1.25}
		}`)
	}))
	defer server.Close()

	dispatcher := NewOnlineDispatcher(OnlineOptions{
		APIURL: server.URL, APIKey: "secret", APIModel: "qwen3-asr-flash",
		Backend: "dashscope", Timeout: time.Second,
	})
	result, err := dispatcher.Transcribe([]byte("fLaCtest"), "zh-cn", "small")
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "你好" || result.Language != "zh" || result.Model != "qwen3-asr-flash" || result.InferenceSeconds != 1.25 {
		t.Fatalf("result = %#v", result)
	}
}

func TestUnknownOnlineProviderFailsClearly(t *testing.T) {
	dispatcher := NewOnlineDispatcher(OnlineOptions{Backend: "wat", Timeout: time.Second})
	_, err := dispatcher.Transcribe(nil, "auto", "small")
	if err == nil || !strings.Contains(err.Error(), "dashscope / openai / generic") {
		t.Fatalf("err = %v", err)
	}
}
