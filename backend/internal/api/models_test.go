package api

import (
	"testing"

	"audiobook/backend/internal/database"
)

func TestValidateDashScopeModelProfile(t *testing.T) {
	profile := database.ModelProfile{
		Name: "DashScope TTS", Kind: "tts", Role: "preset", Provider: "dashscope",
		Model: "qwen3-tts-flash", APIURL: "https://dashscope.aliyuncs.com/api/v1",
	}
	if err := validateModelProfile(profile); err != nil {
		t.Fatal(err)
	}
}

func TestValidateGenericModelProfile(t *testing.T) {
	profile := database.ModelProfile{
		Name: "Custom ASR", Kind: "asr", Role: "small", Provider: "generic",
		Model: "asr-v1", APIURL: "https://api.example.com/infer",
	}
	if err := validateModelProfile(profile); err == nil {
		t.Fatal("expected missing generic template to fail")
	}
	profile.RequestTemplate = `{"audio":"${audio_b64}"}`
	profile.ResponsePath = "$.text"
	if err := validateModelProfile(profile); err != nil {
		t.Fatal(err)
	}
}
