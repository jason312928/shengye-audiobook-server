// Package gateway implements the shared JSON-over-HTTP adapter used to call
// configurable third-party TTS and ASR providers.
package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

type Variables map[string]any

type Config struct {
	URL             string
	APIKey          string
	RequestTemplate string
	ResponsePath    string
	ExtraHeaders    string
	Timeout         time.Duration
	HTTPClient      *http.Client
}

// TemplateClient renders a JSON request, calls a provider and extracts one
// configured response value. Provider-specific interpretation remains in TTS
// or ASR.
type TemplateClient struct {
	config Config
	http   *http.Client
}

func NewTemplateClient(cfg Config) *TemplateClient {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 60 * time.Second
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: cfg.Timeout}
	}
	return &TemplateClient{config: cfg, http: client}
}

func (c *TemplateClient) Call(vars Variables) (string, error) {
	if c.config.URL == "" {
		return "", fmt.Errorf("未配置 api_url")
	}
	if c.config.RequestTemplate == "" {
		return "", fmt.Errorf("未配置 api_request_template")
	}
	if c.config.ResponsePath == "" {
		return "", fmt.Errorf("未配置 api_response_path")
	}
	body := Render(c.config.RequestTemplate, vars)
	if !json.Valid([]byte(body)) {
		return "", fmt.Errorf("api_request_template 渲染后不是合法 JSON")
	}
	raw, status, err := c.postJSON(body)
	if err != nil {
		return "", fmt.Errorf("请求失败: %w", err)
	}
	if status >= http.StatusBadRequest {
		detail := strings.TrimSpace(string(raw))
		if len(detail) > 2000 {
			detail = detail[:2000]
		}
		return "", fmt.Errorf("返回 HTTP %d：%s", status, detail)
	}
	value := Extract(raw, c.config.ResponsePath)
	if value == "" {
		return "", fmt.Errorf("响应中未找到 %s", c.config.ResponsePath)
	}
	return value, nil
}

func (c *TemplateClient) postJSON(body string) ([]byte, int, error) {
	req, err := http.NewRequest(http.MethodPost, c.config.URL, bytes.NewBufferString(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.config.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.config.APIKey)
	}
	for _, line := range strings.Split(c.config.ExtraHeaders, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok && strings.TrimSpace(key) != "" {
			req.Header.Set(strings.TrimSpace(key), strings.TrimSpace(value))
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	return raw, resp.StatusCode, err
}

func Render(src string, vars Variables) string {
	for key, value := range vars {
		replacement := stringify(value)
		src = strings.ReplaceAll(src, "${"+key+"}", replacement)
		src = strings.ReplaceAll(src, "$"+key, replacement)
	}
	return src
}

func stringify(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return jsonStringContents(v)
	case []byte:
		return jsonStringContents(string(v))
	case bool:
		return strconv.FormatBool(v)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}

func jsonStringContents(value string) string {
	raw, err := json.Marshal(value)
	if err != nil || len(raw) < 2 {
		return value
	}
	return string(raw[1 : len(raw)-1])
}

func Extract(raw []byte, path string) string {
	path = strings.TrimSpace(path)
	if !gjson.ValidBytes(raw) || path == "" || path == "$" || !strings.HasPrefix(path, "$") {
		return ""
	}
	path = strings.TrimPrefix(strings.TrimPrefix(path, "$"), ".")
	path = strings.NewReplacer("[", ".", "]", "").Replace(path)
	result := gjson.GetBytes(raw, path)
	if !result.Exists() {
		return ""
	}
	return result.String()
}
