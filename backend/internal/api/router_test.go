package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"audiobook/backend/internal/config"
	"audiobook/backend/internal/controller"
	"audiobook/backend/internal/database"
	"audiobook/backend/internal/observability"
	"audiobook/backend/internal/queue"
)

func testAPI(t *testing.T) (http.Handler, config.Config) {
	t.Helper()
	data := t.TempDir()
	cfg := config.Config{Host: "127.0.0.1", Port: 8787, DataDir: data, DatabasePath: filepath.Join(data, "db.sqlite3"), StaticDir: filepath.Join(data, "dist"), ModelCache: filepath.Join(data, "models"), MaxUploadMB: 10, MaxEPUBFiles: 100, MaxEPUBUnpackedMB: 10, DefaultQuality: "standard", MaxRetries: 2, TTSBackend: "local", TTSModelPreset: "preset", TTSModelClone: "clone", TTSModelDesign: "design", AACBitrate: "96k", WorkerPollSeconds: 1}
	for _, d := range []string{cfg.JobsDir(), cfg.VoicesDir(), cfg.StagingDir(), cfg.CacheDir(), cfg.ModelCache} {
		os.MkdirAll(d, 0o755)
	}
	db, e := database.Open(cfg.DatabasePath)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	if e = db.Initialize(); e != nil {
		t.Fatal(e)
	}
	obs, e := observability.Setup(observability.Config{
		ServiceName:    "audiobook-test",
		ServiceVersion: "0.0.0-test",
		Environment:    "test",
		LogLevel:       "error",
		LogFormat:      "json",
		MetricsEnabled: false,
		TracingEnabled: false,
	})
	if e != nil {
		t.Fatal(e)
	}
	q := queue.New(db, cfg.MaxRetries)
	app := controller.New(cfg, db, q)
	engine, _ := New(Dependencies{
		DB: db, Queue: q, Controller: app, Observe: obs,
	})
	return engine, cfg
}
func multipartRequest(t *testing.T, path, name string, raw []byte, fields map[string]string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	f, e := w.CreateFormFile("file", name)
	if e != nil {
		t.Fatal(e)
	}
	f.Write(raw)
	for k, v := range fields {
		w.WriteField(k, v)
	}
	w.Close()
	r := httptest.NewRequest(http.MethodPost, path, &body)
	r.Header.Set("Content-Type", w.FormDataContentType())
	return r
}
func TestCreateListAndManifest(t *testing.T) {
	router, _ := testAPI(t)
	req := multipartRequest(t, "/api/jobs", "book.txt", []byte("第一章\n这是测试正文。"), map[string]string{"options_json": "{}"})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var job map[string]any
	json.Unmarshal(rec.Body.Bytes(), &job)
	id := job["id"].(string)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/jobs", nil))
	if rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	b, _ := io.ReadAll(rec.Body)
	if !bytes.Contains(b, []byte(id)) {
		t.Fatalf("missing job: %s", b)
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/jobs/"+id+"/manifest", nil))
	if rec.Code != 200 {
		t.Fatalf("manifest %d %s", rec.Code, rec.Body.String())
	}
}
func TestRejectsBinary(t *testing.T) {
	router, _ := testAPI(t)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, multipartRequest(t, "/api/jobs", "book.txt", []byte{'a', 0, 'b'}, nil))
	if rec.Code != 422 {
		t.Fatalf("got %d", rec.Code)
	}
}
