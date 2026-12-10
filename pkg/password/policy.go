package password

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MinLength and MaxLength bound new passwords (counted in characters).
	MinLength = 8
	MaxLength = 128
)

// commonPasswords rejects the most frequently guessed passwords that would otherwise pass the
// length/letter/digit rules.
var commonPasswords = map[string]struct{}{
	"password1": {}, "password123": {}, "passw0rd": {}, "qwerty123": {}, "abc12345": {},
	"admin123": {}, "admin12345": {}, "12345678a": {}, "a12345678": {}, "iloveyou1": {},
	"welcome1": {}, "letmein1": {}, "superadmin1": {}, "sanatadharma1": {}, "usd12345": {},
}

// CheckPolicy validates a new password and returns a user-facing message, or "" when it is
// acceptable. The same rules are mirrored in siakad-frontend (features/auth/passwordPolicy.ts).
func CheckPolicy(plain, username string) string {
	length := utf8.RuneCountInString(plain)
	if length < MinLength {
		return "Kata sandi minimal 8 karakter."
	}
	if length > MaxLength {
		return "Kata sandi maksimal 128 karakter."
	}
	var hasLetter, hasDigit bool
	for _, r := range plain {
		switch {
		case unicode.IsLetter(r):
			hasLetter = true
		case unicode.IsDigit(r):
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return "Kata sandi harus mengandung huruf dan angka."
	}
	lower := strings.ToLower(plain)
	if u := strings.ToLower(strings.TrimSpace(username)); len(u) >= 3 && strings.Contains(lower, u) {
		return "Kata sandi tidak boleh mengandung username."
	}
	if _, common := commonPasswords[lower]; common {
		return "Kata sandi terlalu mudah ditebak. Gunakan kombinasi lain."
	}
	return ""
}
