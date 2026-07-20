package asr

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// normaliser strips whitespace, punctuation and case so we compare
// apples to apples between model_text and the ASR transcript.
func normaliser(in string) string {
	t := transform.Chain(norm.NFKD, runes.Remove(runes.In(unicode.Mn)), norm.NFC, runes.Remove(runes.In(unicode.Punct)), runes.Remove(runes.In(unicode.Space)))
	out, _, err := transform.String(t, in)
	if err != nil {
		return in
	}
	return strings.ToLower(strings.TrimSpace(out))
}

// characterSimilarity returns 1 - levenshtein / max(len(a), len(b)).
// It is a coarse metric that over-weights typos on short text.
func characterSimilarity(a, b string) float64 {
	na := normaliser(a)
	nb := normaliser(b)
	if na == "" && nb == "" {
		return 1
	}
	if na == "" || nb == "" {
		return 0
	}
	dist := levenshtein([]rune(na), []rune(nb))
	max := len([]rune(na))
	if l := len([]rune(nb)); l > max {
		max = l
	}
	if max == 0 {
		return 1
	}
	return 1 - float64(dist)/float64(max)
}

// levenshtein computes the edit distance between two rune slices.
// It uses O(n) memory which is fine for the short ASR transcripts
// we see (a few hundred characters at most).
func levenshtein(a, b []rune) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := 0; j <= len(b); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := cur[j-1] + 1
			sub := prev[j-1] + cost
			min := del
			if ins < min {
				min = ins
			}
			if sub < min {
				min = sub
			}
			cur[j] = min
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// assess computes character + phonetic similarity and decides whether
// the segment passes the quality gate. Phonetic similarity is a
// stand-in until we wire up a pinyin library; for now it equals
// character similarity, which keeps the call site honest. The short
// text branch applies the higher short_phonetic_similarity gate.
func assess(seg map[string]any, transcript string, acceptSim, shortPhoneSim float64) Assessment {
	modelText, _ := seg["model_text"].(string)
	char := characterSimilarity(modelText, transcript)
	phon := char // placeholder — wire pypinyin port later
	short := len(normaliser(modelText)) < 6
	effective := char
	threshold := acceptSim
	if short {
		effective = phon
		threshold = shortPhoneSim
	}
	passed := effective >= threshold
	reason := ""
	if !passed {
		if short {
			reason = "短句拼音相似度不足"
		} else {
			reason = "字符相似度不足"
		}
	}
	return Assessment{
		Passed:              passed,
		CharacterSimilarity: char,
		PhoneticSimilarity:  phon,
		EffectiveSimilarity: effective,
		Reason:              reason,
	}
}
