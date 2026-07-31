package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(http.MethodGet, "/api/version", nil)

	(&API{ServiceVersion: "1.2.3"}).version(context)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	var payload struct {
		ServerVersion string   `json:"server_version"`
		APIVersion    int      `json:"api_version"`
		Capabilities  []string `json:"capabilities"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.ServerVersion != "1.2.3" || payload.APIVersion != 1 {
		t.Fatalf("unexpected version payload: %+v", payload)
	}
	if len(payload.Capabilities) == 0 {
		t.Fatal("capabilities must not be empty")
	}
}
