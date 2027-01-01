package datamask

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	cnIDCardRE  = regexp.MustCompile(`(?i)[1-9]\d{5}(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dX]`)
	bankCardRE  = regexp.MustCompile(`(?:\d{4}[ -]){3}\d{4,7}|\d{16,19}`)
	cnMobileRE  = regexp.MustCompile(`1[3-9]\d{9}`)
	landlineRE  = regexp.MustCompile(`0\d{2,3}-\d{7,8}`)
	emailPIIRE  = regexp.MustCompile(`[A-Za-z0-9._%+\-*]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	coordPairRE = regexp.MustCompile(`-?\d{1,3}\.\d{5,}\s*,\s*-?\d{1,3}\.\d{5,}`)
	ipv4RE      = regexp.MustCompile(`\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}`)
)

// MaskPII masks sensitive customer PII in strict precedence order:
// resident ID -> bank card -> mobile phone -> landline -> email -> coordinates -> IPv4.
// E-commerce order IDs (e.g. ORD-20260401001), carrier tracking numbers (e.g. SF1234567890),
// SKUs, loopback IPs, and version strings are preserved.
func MaskPII(text string) string {
	if text == "" {
		return ""
	}

	// 1. 18-digit Chinese national ID numbers.
	out := replaceBounded(text, cnIDCardRE, func(_ string, _, _ int, match string) string {
		if len(match) != 18 {
			return match
		}
		return match[:3] + "***********" + match[len(match)-4:]
	})

	// 2. 16-19 digit bank card numbers (contiguous or space/hyphen grouped).
	out = replaceBounded(out, bankCardRE, func(_ string, _, _ int, match string) string {
		digits := stripNonDigits(match)
		if len(digits) < 16 || len(digits) > 19 {
			return match
		}
		return digits[:4] + strings.Repeat("*", len(digits)-8) + digits[len(digits)-4:]
	})

	// 3. 11-digit Chinese mobile numbers.
	out = replaceBounded(out, cnMobileRE, func(_ string, _, _ int, match string) string {
		if len(match) != 11 {
			return match
		}
		return match[:3] + "****" + match[7:]
	})

	// 4. Landline phone numbers (e.g. 010-12345678).
	out = replaceBounded(out, landlineRE, func(_ string, _, _ int, match string) string {
		area, num, ok := strings.Cut(match, "-")
		if !ok || len(num) < 4 {
			return match
		}
		return area + "-****" + num[len(num)-4:]
	})

	// 5. Email addresses (idempotent when local part already contains '*').
	out = emailPIIRE.ReplaceAllStringFunc(out, func(match string) string {
		local, domain, ok := strings.Cut(match, "@")
		if !ok || local == "" {
			return "***"
		}
		if strings.Contains(local, "*") {
			return match
		}
		if len(local) <= 1 {
			return "***@" + domain
		}
		return local[:1] + "***@" + domain
	})

	// 6. GPS coordinate pairs.
	out = coordPairRE.ReplaceAllString(out, "[MASKED_COORD]")

	// 7. Non-loopback IPv4 addresses (preserving version strings such as v1.2.3.4).
	out = maskIPv4(out)

	return out
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isASCIIWordByte(b byte) bool {
	return isASCIILetter(b) || (b >= '0' && b <= '9') || b == '_'
}

// hasASCIIBoundaries prevents masking digits embedded inside ASCII identifiers
// (e.g. SF13812345678 or ORD-13812345678) while still matching PII adjacent to CJK prose.
func hasASCIIBoundaries(s string, start, end int) bool {
	if start > 0 {
		prev := s[start-1]
		if isASCIIWordByte(prev) {
			return false
		}
		if prev == '-' && start >= 2 && isASCIILetter(s[start-2]) {
			return false
		}
	}
	if end < len(s) && isASCIIWordByte(s[end]) {
		return false
	}
	return true
}

func replaceBounded(s string, re *regexp.Regexp, fn func(full string, start, end int, match string) string) string {
	idxs := re.FindAllStringIndex(s, -1)
	if len(idxs) == 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	cursor := 0
	for _, pair := range idxs {
		start, end := pair[0], pair[1]
		b.WriteString(s[cursor:start])
		match := s[start:end]
		if hasASCIIBoundaries(s, start, end) {
			b.WriteString(fn(s, start, end, match))
		} else {
			b.WriteString(match)
		}
		cursor = end
	}
	b.WriteString(s[cursor:])
	return b.String()
}

func stripNonDigits(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := range len(s) {
		if s[i] >= '0' && s[i] <= '9' {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func maskIPv4(s string) string {
	return replaceBounded(s, ipv4RE, func(full string, start, _ int, match string) string {
		if start > 0 && (full[start-1] == 'v' || full[start-1] == 'V') {
			return match
		}
		if match == "127.0.0.1" || match == "0.0.0.0" {
			return match
		}
		var parts [4]string
		idx := 0
		for part := range strings.SplitSeq(match, ".") {
			if idx >= 4 {
				return match
			}
			n, err := strconv.Atoi(part)
			if err != nil || n < 0 || n > 255 {
				return match
			}
			parts[idx] = part
			idx++
		}
		if idx != 4 {
			return match
		}
		return parts[0] + "." + parts[1] + ".***.***"
	})
}
