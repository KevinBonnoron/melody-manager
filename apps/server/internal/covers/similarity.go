package covers

import (
	"regexp"
	"strings"
	"unicode"
)

var folded = strings.NewReplacer(
	"à", "a", "á", "a", "â", "a", "ã", "a", "ä", "a", "å", "a", "ā", "a", "ă", "a", "ą", "a",
	"ç", "c", "ć", "c", "č", "c",
	"ď", "d", "đ", "d",
	"è", "e", "é", "e", "ê", "e", "ë", "e", "ē", "e", "ė", "e", "ę", "e", "ě", "e",
	"ì", "i", "í", "i", "î", "i", "ï", "i", "ī", "i", "ı", "i",
	"ł", "l", "ľ", "l",
	"ñ", "n", "ń", "n", "ň", "n",
	"ò", "o", "ó", "o", "ô", "o", "õ", "o", "ö", "o", "ø", "o", "ō", "o", "ő", "o",
	"ř", "r",
	"ś", "s", "š", "s", "ş", "s", "ß", "ss",
	"ť", "t",
	"ù", "u", "ú", "u", "û", "u", "ü", "u", "ū", "u", "ů", "u", "ű", "u",
	"ý", "y", "ÿ", "y",
	"ź", "z", "ž", "z", "ż", "z",
	"æ", "ae", "œ", "oe",
)

func normalizeName(s string) string {
	s = folded.Replace(strings.ToLower(s))
	s = strings.ReplaceAll(s, "&", " and ")
	s = dropTrailingGroups(s)

	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

var numbered = regexp.MustCompile(`\b(vol|volume|disc|disk|cd|part|pt|book)\b\.?\s*\d`)

// Numbered groups ("(Vol. 2)", "[Disc 2]") tell releases apart, so they are kept.
func dropTrailingGroups(s string) string {
	cur := strings.TrimSpace(s)
	var kept []string
	for {
		var open string
		switch {
		case strings.HasSuffix(cur, ")"):
			open = "("
		case strings.HasSuffix(cur, "]"):
			open = "["
		default:
			return joinKept(cur, kept)
		}
		at := strings.LastIndex(cur, open)
		if at <= 0 {
			return joinKept(cur, kept)
		}
		if group := cur[at:]; numbered.MatchString(group) {
			kept = append([]string{group}, kept...)
		}
		cur = strings.TrimSpace(cur[:at])
	}
}

func joinKept(cur string, kept []string) string {
	return strings.TrimSpace(cur + " " + strings.Join(kept, " "))
}

// similarity scores two names 0..100; names with different digits ("Vol. 1", "Vol. 2") score at most 50.
func similarity(a, b string) int {
	na, nb := normalizeName(a), normalizeName(b)
	if na == "" || nb == "" {
		return 0
	}
	if na == nb {
		return 100
	}
	if digitsOf(na) != digitsOf(nb) {
		return 50 * ratio(na, nb) / 100
	}
	return min(99, ratio(na, nb))
}

func digitsOf(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func ratio(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	longest := max(len(ra), len(rb))
	if longest == 0 {
		return 100
	}
	return 100 * (longest - levenshtein(ra, rb)) / longest
}

func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
