package marketingprefs

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
)

// Unsubscribe links (#370) carry a token that names the account and proves we
// made it:
//
//	u1.<base64url(userId)>.<base64url(HMAC-SHA256(key, "indifferent-unsubscribe-v1:" + userId))>
//
// It needs no storage and no sign-in, so a link keeps working from any device
// for as long as the key stays the same. All a token can do is unsubscribe the
// one account it names, and only we can make one. Rotating the key breaks
// every link already sent, which is the way to revoke them all.

const (
	tokenPrefix = "u1"
	macContext  = "indifferent-unsubscribe-v1:"
	// MinKeyBytes is the shortest signing key accepted.
	MinKeyBytes = 32
	// maxTokenLen bounds what Verify will look at.
	maxTokenLen = 512
)

// ErrInvalidToken is returned for a token that is malformed or not ours.
var ErrInvalidToken = errors.New("invalid unsubscribe token")

// Signer makes and checks unsubscribe tokens.
type Signer struct {
	key []byte
}

// NewSigner returns a Signer for a hex-encoded key of at least MinKeyBytes
// bytes, or an error. The key is the UNSUBSCRIBE_SIGNING_KEY setting.
func NewSigner(hexKey string) (*Signer, error) {
	key, err := hex.DecodeString(strings.TrimSpace(hexKey))
	if err != nil {
		return nil, errors.New("unsubscribe signing key must be hex")
	}
	if len(key) < MinKeyBytes {
		return nil, errors.New("unsubscribe signing key is too short")
	}
	return &Signer{key: key}, nil
}

// Token returns the unsubscribe token for an account.
func (s *Signer) Token(userID string) string {
	enc := base64.RawURLEncoding
	return tokenPrefix + "." + enc.EncodeToString([]byte(userID)) + "." + enc.EncodeToString(s.mac(userID))
}

// Verify returns the account a token names, or ErrInvalidToken.
func (s *Signer) Verify(token string) (string, error) {
	if s == nil || len(token) > maxTokenLen {
		return "", ErrInvalidToken
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != tokenPrefix {
		return "", ErrInvalidToken
	}
	enc := base64.RawURLEncoding
	id, err1 := enc.DecodeString(parts[1])
	sig, err2 := enc.DecodeString(parts[2])
	if err1 != nil || err2 != nil || len(id) == 0 {
		return "", ErrInvalidToken
	}
	userID := string(id)
	if !hmac.Equal(sig, s.mac(userID)) {
		return "", ErrInvalidToken
	}
	return userID, nil
}

func (s *Signer) mac(userID string) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(macContext + userID))
	return m.Sum(nil)
}
