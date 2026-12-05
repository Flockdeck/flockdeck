package secure

import (
	"crypto/ed25519"
	"crypto/mldsa"
)

// SignGrant is a device's ML-DSA signature of a grant message. Its Ed25519 one
// is a plain signature of the same bytes, which a browser makes with
// WebCrypto. The message's label keeps both apart from every other signature.
func SignGrant(mldsaSeed, message []byte) ([]byte, error) {
	key, err := mldsa.NewPrivateKey(mldsa.MLDSA87(), mldsaSeed)
	if err != nil {
		return nil, err
	}
	return key.Sign(nil, message, &mldsa.Options{})
}

// VerifyGrant reports whether both identity keys signed the message.
func VerifyGrant(k PublicKeys, message, mldsaSig, ed25519Sig []byte) bool {
	pk, err := mldsa.NewPublicKey(mldsa.MLDSA87(), k.MLDSA)
	if err != nil || len(k.Ed25519) != ed25519.PublicKeySize {
		return false
	}
	return mldsa.Verify(pk, message, mldsaSig, &mldsa.Options{}) == nil &&
		ed25519.Verify(k.Ed25519, message, ed25519Sig)
}
