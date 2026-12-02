// Package names validates and normalizes DNS-safe resource names used in
// mesh service discovery (<service>.<project>.internal).
package names

import "strings"

// MaxLen is the DNS label length limit we enforce for project/service names.
const MaxLen = 63

// Valid reports whether s is a DNS-safe resource name: lowercase letters,
// digits, and interior dashes ([a-z0-9]([a-z0-9-]*[a-z0-9])?).
func Valid(s string) bool {
	if s == "" || len(s) > MaxLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '-' && i > 0 && i < len(s)-1:
		default:
			return false
		}
	}
	return true
}

// Slug makes a DNS label from an arbitrary name (spaces and punctuation
// become dashes). Used for public hostnames and for internal DNS when a
// stored name is not Valid.
func Slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.TrimRight(b.String(), "-")
	if len(out) > 60 {
		out = strings.TrimRight(out[:60], "-")
	}
	return out
}

// Match reports whether stored name equals or slug-matches a DNS label.
func Match(stored, label string) bool {
	if stored == "" || label == "" {
		return false
	}
	if strings.EqualFold(stored, label) {
		return true
	}
	return Slug(stored) == strings.ToLower(label)
}
