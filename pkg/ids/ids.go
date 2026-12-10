// Package ids generates primary keys: UUID v7 (time-ordered) as required by dokumen 05, 5.2, so
// InnoDB clustered indexes stay append-mostly.
package ids

import "github.com/google/uuid"

// New returns a new UUID v7 string.
func New() string {
	u, err := uuid.NewV7()
	if err != nil {
		return uuid.NewString()
	}
	return u.String()
}

// Valid reports whether s is a well-formed UUID.
func Valid(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil && len(s) == 36
}
