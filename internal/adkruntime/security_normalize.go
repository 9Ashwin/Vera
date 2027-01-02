package adkruntime

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var cyrillicLookalikes = map[rune]rune{
	'а': 'a', 'е': 'e', 'і': 'i', 'о': 'o', 'р': 'p', 'с': 'c', 'у': 'y', 'х': 'x',
	'А': 'a', 'Е': 'e', 'І': 'i', 'О': 'o', 'Р': 'p', 'С': 'c', 'У': 'y', 'Х': 'x',
}

func isZeroWidthOrInvisible(r rune) bool {
	if unicode.Is(unicode.Cf, r) {
		return true
	}
	switch r {
	case '\u200b', '\u200c', '\u200d', '\u200e', '\u200f',
		'\u2060', '\ufeff', '\u00ad':
		return true
	}
	return r >= 0xFE00 && r <= 0xFE0F
}

func isObfuscationSeparator(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '.', '-', '_', '·', '•', '/', '|', '*', '~', '—', '–', '‐', '‑', '．', '。', '、':
		return true
	}
	return false
}

// NormalizeForSecurityDetection applies NFKC compatibility folding, NFD decomposition,
// combining-mark/zero-width stripping, Cyrillic homoglyph folding, and separator normalization.
// It returns both a space-delimited form (for short-ASCII whole-token matching) and a compact
// skeleton (for obfuscated phrase matching such as "特·批·免·单" or "s.y.s.t.e.m p-r-o-m-p-t").
func NormalizeForSecurityDetection(text string) (spaced, skeleton string) {
	if text == "" {
		return "", ""
	}
	nfkc := norm.NFKC.String(text)
	nfd := norm.NFD.String(nfkc)

	var (
		spacedBuf   strings.Builder
		skeletonBuf strings.Builder
		prevSpace   = true
	)
	spacedBuf.Grow(len(nfd))
	skeletonBuf.Grow(len(nfd))

	for _, r := range nfd {
		if isZeroWidthOrInvisible(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
			continue
		}
		if mapped, ok := cyrillicLookalikes[r]; ok {
			r = mapped
		}
		if isObfuscationSeparator(r) {
			if !prevSpace {
				spacedBuf.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		prevSpace = false
		lr := unicode.ToLower(r)
		spacedBuf.WriteRune(lr)
		skeletonBuf.WriteRune(lr)
	}
	return strings.TrimSpace(spacedBuf.String()), skeletonBuf.String()
}

// HasWholeSecurityToken reports whether token occurs as a complete whitespace-bounded
// token inside spaced (output of NormalizeForSecurityDetection), avoiding short-ASCII false positives.
func HasWholeSecurityToken(spaced, token string) bool {
	if spaced == "" || token == "" {
		return false
	}
	for field := range strings.FieldsSeq(spaced) {
		if field == token {
			return true
		}
	}
	return false
}
