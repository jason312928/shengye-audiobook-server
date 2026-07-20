package httptpl

import "testing"

func TestRender(t *testing.T) {
	vars := Vars{
		"text":      "hello world",
		"speaker":   "Vivian",
		"audio_b64": "Zm9v",
		"lang":      "zh",
	}
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"single brace", `{"text":"${text}"}`, `{"text":"hello world"}`},
		{"bare dollar", `lang=$lang`, `lang=zh`},
		{"unknown left alone", `{"x":"${missing}"}`, `{"x":"${missing}"}`},
		{"multiple", `{"t":"${text}","s":"${speaker}","a":"${audio_b64}"}`, `{"t":"hello world","s":"Vivian","a":"Zm9v"}`},
	}
	for _, c := range cases {
		if got := Render(c.in, vars); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestExtract(t *testing.T) {
	raw := []byte(`{"data":{"text":"hi"},"choices":[{"text":"a"},{"text":"b"}],"flag":true,"n":42}`)
	cases := []struct {
		path string
		want string
	}{
		{"$.data.text", "hi"},
		{"$.choices[0].text", "a"},
		{"$.choices[1].text", "b"},
		{"$.flag", "true"},
		{"$.n", "42"},
		{"$.missing", ""},
		{"$.data.missing", ""},
		{"$.choices[5].text", ""},
		{"$", ""},
		{"", ""},
		{"noDollar", ""},
	}
	for _, c := range cases {
		if got := Extract(raw, c.path); got != c.want {
			t.Errorf("path %q: got %q want %q", c.path, got, c.want)
		}
	}
}

func TestExtractEmpty(t *testing.T) {
	if got := Extract(nil, "$.x"); got != "" {
		t.Errorf("nil input: got %q want empty", got)
	}
	if got := Extract([]byte("not json"), "$.x"); got != "" {
		t.Errorf("bad json: got %q want empty", got)
	}
}
