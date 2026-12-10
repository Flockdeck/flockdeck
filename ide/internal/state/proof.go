package state

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
)

// A window or the launcher reads the host's address from host.json. A host
// that died leaves the file behind, and another program can later listen on
// that port: opening it with the token would hand the token to that program's
// page. So before trusting the address the caller asks for a proof that the
// host there holds the token, without sending the token: it sends a random
// challenge, and only the host can answer with its HMAC.
const (
	ProofPath            = "/flockdeck/host-proof"
	ProofChallengeHeader = "X-Flockdeck-Challenge"
	ProofHeader          = "X-Flockdeck-Proof"
	maxChallenge         = 128
)

// Proof is the answer to challenge for a host whose token is token.
func Proof(token, challenge string) string {
	m := hmac.New(sha256.New, []byte(token))
	m.Write([]byte("flockdeck host proof\x00"))
	m.Write([]byte(challenge))
	return hex.EncodeToString(m.Sum(nil))
}

// ValidProof reports whether proof answers challenge for token.
func ValidProof(token, challenge, proof string) bool {
	return hmac.Equal([]byte(Proof(token, challenge)), []byte(proof))
}

// ProofHandler answers ProofPath for the host whose token is token.
func ProofHandler(token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := r.Header.Get(ProofChallengeHeader)
		if r.Method != http.MethodGet || len(c) < 16 || len(c) > maxChallenge {
			http.Error(w, "a challenge is needed", http.StatusBadRequest)
			return
		}
		w.Header().Set(ProofHeader, Proof(token, c))
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	})
}
