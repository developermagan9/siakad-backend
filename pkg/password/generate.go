package password

import (
	"crypto/rand"
	"math/big"
)

const (
	genLetters = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ"
	genDigits  = "23456789"
)

// Generate returns a random temporary password of the given length (min 10) with letters and digits
// and without look-alike characters (0/O, 1/l/I). It always satisfies CheckPolicy.
func Generate(length int) string {
	if length < 10 {
		length = 10
	}
	all := genLetters + genDigits
	out := make([]byte, length)
	out[0] = pick(genLetters)
	out[1] = pick(genDigits)
	for i := 2; i < length; i++ {
		out[i] = pick(all)
	}
	// Shuffle so the guaranteed letter/digit are not always first.
	for i := length - 1; i > 0; i-- {
		j := randInt(i + 1)
		out[i], out[j] = out[j], out[i]
	}
	return string(out)
}

func pick(set string) byte { return set[randInt(len(set))] }

func randInt(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return int(v.Int64())
}
