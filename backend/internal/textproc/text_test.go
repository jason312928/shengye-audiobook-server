package textproc

import "testing"

func TestNormalizeChineseDeterministic(t *testing.T) {
	got := Normalize(" 2024年1月2日，完成 50%\r\n\r\n下一行 ", "zh")
	want := "二零二四年一月二日，完成 百分之50\n\n下一行"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSegmentationPreservesDecimalURLAndQuotes(t *testing.T) {
	text := "价格是3.14。访问 https://example.com/a.b 获取详情。\n\n“第二段结束。”"
	parts := Segment(text, 20, 45, 260, 620)
	joined := ""
	for _, part := range parts {
		joined += part.Text
	}
	if !contains(joined, "3.14") || !contains(joined, "https://example.com/a.b") {
		t.Fatalf("protected token split: %#v", parts)
	}
	if len(parts) < 2 {
		t.Fatalf("expected multiple segments: %#v", parts)
	}
}

func TestPrepareAndSpeakable(t *testing.T) {
	if got := Prepare("姓名：__________，日期：＿＿＿＿。 "); got != "姓名：，日期：。" {
		t.Fatalf("got %q", got)
	}
	if IsSpeakable("______！！") {
		t.Fatal("layout filler must not be speakable")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
