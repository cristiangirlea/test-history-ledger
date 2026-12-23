package ledger

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
)

// fingerprintDomain versions the fingerprint scheme. Changing how identity
// fields are derived or hashed requires a new domain string.
const fingerprintDomain = "test-history-ledger/fingerprint/v1"

// TestID is the logical identity of a test case, independent of any run.
type TestID struct {
	Suite  string
	Class  string
	Case   string
	Params string
}

// Fingerprint returns a stable 16-character hex identifier for a test
// identity. Every field is length-prefixed before hashing, so different
// field splits can never produce the same input to the hash.
func Fingerprint(id TestID) string {
	h := sha256.New()
	for _, field := range []string{fingerprintDomain, id.Suite, id.Class, id.Case, id.Params} {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(field)))
		h.Write(n[:])
		h.Write([]byte(field))
	}
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:8])
}
