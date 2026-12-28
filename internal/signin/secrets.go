package signin

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
)

// newSecret returns 32 random bytes as text: a state, a PKCE verifier or a
// session cookie's value.
func newSecret() string {
	b := make([]byte, 32)
	rand.Read(b) // never fails: crypto/rand ends the process instead
	return base64.RawURLEncoding.EncodeToString(b)
}

// hashSecret is what the database holds of a value only its owner should have.
// The values are random and long, so a fast hash is enough.
func hashSecret(value string) []byte {
	sum := sha256.Sum256([]byte(value))
	return sum[:]
}

// sealer encrypts what the database must hold and nobody should read there.
type sealer struct{ aead cipher.AEAD }

func newSealer(key []byte) (*sealer, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &sealer{aead}, nil
}

// seal encrypts value. what says which value of which record it is; opening
// it as another fails, so one cannot be put in another's place.
func (s *sealer) seal(value, what string) []byte {
	nonce := make([]byte, s.aead.NonceSize())
	rand.Read(nonce)
	return s.aead.Seal(nonce, nonce, []byte(value), []byte(what))
}

func (s *sealer) open(sealed []byte, what string) (string, error) {
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return "", errors.New("a stored value is too short to be one of ours")
	}
	value, err := s.aead.Open(nil, sealed[:n], sealed[n:], []byte(what))
	if err != nil {
		return "", errors.New("a stored value cannot be decrypted; was HADRON_SESSION_KEY changed?")
	}
	return string(value), nil
}
