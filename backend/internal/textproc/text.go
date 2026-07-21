package textproc

import (
	"regexp"
	"strings"
	"unicode"

	"audiobook/backend/internal/domain"

	"golang.org/x/text/unicode/norm"
)

var (
	invisible        = regexp.MustCompile(`[\x00-\x08\x0b\x0c\x0e-\x1f\x7f\x{200b}\x{200c}\x{200d}\x{2060}\x{feff}]`)
	spaces           = regexp.MustCompile(`[\t\x{00a0}\x{1680}\x{2000}-\x{200a}\x{202f}\x{205f}\x{3000} ]+`)
	blanks           = regexp.MustCompile(`\n[ \t]*\n(?:[ \t]*\n)+`)
	zhYear           = regexp.MustCompile(`(^|[^0-9])([0-9]{4})年`)
	zhDate           = regexp.MustCompile(`(^|[^0-9])([0-9]{1,2})月([0-9]{1,2})日`)
	zhPercent        = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)%`)
	layoutFillers    = regexp.MustCompile(`[_＿﹍﹎]{2,}`)
	spaceBeforePunct = regexp.MustCompile(`[ \t]+([，。！？；：、,.!?;:])`)
	paragraphBreak   = regexp.MustCompile(`\n\s*\n+`)
	urlPattern       = regexp.MustCompile(`(?i)https?://[^\s”’」』】）》〉〕，。！？!?；;]+|www\.[^\s”’」』】）》〉〕，。！？!?；;]+`)
	abbreviation     = regexp.MustCompile(`(?i)\b(?:Mr|Mrs|Ms|Dr|Prof|Sr|Jr|St|vs|etc|e\.g|i\.e)\.$`)
)

const zhDigits = "零一二三四五六七八九"

func common(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	s = norm.NFC.String(s)
	s = invisible.ReplaceAllString(s, "")
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(spaces.ReplaceAllString(lines[i], " "))
	}
	s = strings.Join(lines, "\n")
	s = blanks.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

func digitsZH(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune([]rune(zhDigits)[r-'0'])
		}
	}
	return b.String()
}
func smallIntZH(s string) string {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	d := []rune(zhDigits)
	if n < 10 {
		return string(d[n])
	}
	if n < 20 {
		if n%10 == 0 {
			return "十"
		}
		return "十" + string(d[n%10])
	}
	if n < 100 {
		out := string(d[n/10]) + "十"
		if n%10 != 0 {
			out += string(d[n%10])
		}
		return out
	}
	return digitsZH(s)
}

func normalizeZH(s string) string {
	r := []rune(s)
	for i := 1; i+1 < len(r); i++ {
		if unicode.Is(unicode.Han, r[i-1]) && unicode.Is(unicode.Han, r[i+1]) {
			switch r[i] {
			case ',':
				r[i] = '，'
			case ':':
				r[i] = '：'
			case ';':
				r[i] = '；'
			case '!':
				r[i] = '！'
			case '?':
				r[i] = '？'
			}
		}
	}
	s = strings.ReplaceAll(string(r), "...", "……")
	s = zhYear.ReplaceAllStringFunc(s, func(m string) string {
		parts := zhYear.FindStringSubmatch(m)
		return parts[1] + digitsZH(parts[2]) + "年"
	})
	s = zhDate.ReplaceAllStringFunc(s, func(m string) string {
		parts := zhDate.FindStringSubmatch(m)
		return parts[1] + smallIntZH(parts[2]) + "月" + smallIntZH(parts[3]) + "日"
	})
	s = zhPercent.ReplaceAllString(s, "百分之$1")
	return s
}

func Normalize(s, language string) string {
	s = common(s)
	l := strings.ToLower(language)
	if strings.HasPrefix(l, "zh") || l == "chinese" {
		s = normalizeZH(s)
	}
	if strings.HasPrefix(l, "ja") || l == "japanese" {
		s = strings.ReplaceAll(s, "...", "……")
	}
	if strings.HasPrefix(l, "en") || l == "english" {
		repls := []struct {
			re   *regexp.Regexp
			with string
		}{
			{regexp.MustCompile(`(?i)\bNo\.(\s*[0-9])`), `number $1`}, {regexp.MustCompile(`\bMr\.(\s+[A-Z])`), `Mister$1`},
			{regexp.MustCompile(`\bMrs\.(\s+[A-Z])`), `Missus$1`}, {regexp.MustCompile(`\bDr\.(\s+[A-Z])`), `Doctor$1`},
		}
		for _, x := range repls {
			s = x.re.ReplaceAllString(s, x.with)
		}
	}
	return common(s)
}

func Prepare(s string) string {
	return common(spaceBeforePunct.ReplaceAllString(layoutFillers.ReplaceAllString(s, ""), "$1"))
}
func IsSpeakable(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return true
		}
	}
	return false
}

func protected(text []rune) map[int]bool {
	p := map[int]bool{}
	source := string(text)
	for _, loc := range urlPattern.FindAllStringIndex(source, -1) {
		start := len([]rune(source[:loc[0]]))
		end := start + len([]rune(source[loc[0]:loc[1]]))
		for i := start; i < end; i++ {
			p[i] = true
		}
	}
	for i := 1; i+1 < len(text); i++ {
		if (text[i] == '.' || text[i] == '。') && unicode.IsDigit(text[i-1]) && unicode.IsDigit(text[i+1]) {
			p[i] = true
		}
	}
	return p
}

func sentenceUnits(paragraph string) []string {
	r := []rune(paragraph)
	p := protected(r)
	var out []string
	start := 0
	for i := 0; i < len(r); i++ {
		ch := r[i]
		strong := strings.ContainsRune("。！？!?\n.", ch)
		if !strong || p[i] {
			continue
		}
		candidate := strings.TrimSpace(string(r[start : i+1]))
		if ch == '.' && abbreviation.MatchString(candidate) {
			continue
		}
		end := i + 1
		for end < len(r) && strings.ContainsRune("”’」』】）》〉〕\"'", r[end]) {
			end++
		}
		if u := strings.TrimSpace(string(r[start:end])); u != "" {
			out = append(out, u)
		}
		start = end
		i = end - 1
	}
	if tail := strings.TrimSpace(string(r[start:])); tail != "" {
		out = append(out, tail)
	}
	return out
}

func splitOversized(s string, maximum int) []string {
	r := []rune(s)
	if len(r) <= maximum {
		return []string{s}
	}
	p := protected(r)
	var out []string
	start := 0
	for len(r)-start > maximum {
		lower := start + max(40, int(float64(maximum)*.55))
		upper := start + maximum
		cut := -1
		for i := upper - 1; i >= lower; i-- {
			if !p[i] && (strings.ContainsRune("；;：:,，、", r[i]) || unicode.IsSpace(r[i])) {
				cut = i + 1
				break
			}
		}
		if cut < 0 {
			cut = upper
			if p[cut] {
				for cut > start && p[cut-1] {
					cut--
				}
				if cut == start {
					cut = upper
					for cut < len(r) && p[cut] {
						cut++
					}
				}
			}
		}
		if part := strings.TrimSpace(string(r[start:cut])); part != "" {
			out = append(out, part)
		}
		start = cut
	}
	if tail := strings.TrimSpace(string(r[start:])); tail != "" {
		out = append(out, tail)
	}
	return out
}

func Segment(text string, target, maximum, sentencePause, paragraphPause int) []domain.SegmentDraft {
	parts := paragraphBreak.Split(text, -1)
	result := []domain.SegmentDraft{}
	current := ""
	flush := func(pause int) {
		if strings.TrimSpace(current) != "" {
			result = append(result, domain.SegmentDraft{Position: len(result), Text: strings.TrimSpace(current), PauseAfterMS: pause})
			current = ""
		}
	}
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			clean = append(clean, p)
		}
	}
	for pi, paragraph := range clean {
		units := []string{}
		for _, sentence := range sentenceUnits(paragraph) {
			units = append(units, splitOversized(sentence, maximum)...)
		}
		for ui, unit := range units {
			sep := ""
			if ui == 0 && current != "" {
				sep = "\n\n"
			}
			if current != "" && len([]rune(current+sep+unit)) > maximum {
				pause := sentencePause
				if ui == 0 {
					pause = paragraphPause
				}
				flush(pause)
				sep = ""
			}
			current += sep + unit
			if len([]rune(current)) >= target {
				pause := sentencePause
				if ui == len(units)-1 && pi < len(clean)-1 {
					pause = paragraphPause
				}
				flush(pause)
			}
		}
	}
	flush(sentencePause)
	return result
}
