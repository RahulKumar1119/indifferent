package marketingprefs

import (
	"strings"
	"testing"
)

const keyA = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
const keyB = "ff0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

func signer(t *testing.T, key string) *Signer {
	t.Helper()
	s, err := NewSigner(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestToken_RoundTrip(t *testing.T) {
	s := signer(t, keyA)
	for _, id := range []string{"0f8fad5b-d9cb-469f-a165-70867728950e", "google-1234567890", "a.b.c", "ü"} {
		tok := s.Token(id)
		if strings.ContainsAny(tok, "+/=&?#% ") {
			t.Errorf("token %q is not URL-safe", tok)
		}
		got, err := s.Verify(tok)
		if err != nil || got != id {
			t.Errorf("Verify(Token(%q)) = %q, %v", id, got, err)
		}
	}
}

func TestToken_RefusesWhatWeDidNotMake(t *testing.T) {
	s := signer(t, keyA)
	good := s.Token("user-1")
	parts := strings.Split(good, ".")
	other := signer(t, keyB).Token("user-1")
	// Someone else's id with user-1's signature.
	swapped := parts[0] + "." + strings.Split(s.Token("user-2"), ".")[1] + "." + parts[2]
	tampered := good[:len(good)-2] + "AA"
	if strings.HasSuffix(good, "AA") {
		tampered = good[:len(good)-2] + "BB"
	}
	for name, tok := range map[string]string{
		"empty":          "",
		"other key":      other,
		"swapped id":     swapped,
		"tampered":       tampered,
		"wrong version":  "u2." + parts[1] + "." + parts[2],
		"two parts":      parts[0] + "." + parts[1],
		"four parts":     good + ".x",
		"not base64":     "u1.!!!." + parts[2],
		"empty id":       "u1.." + parts[2],
		"too long":       "u1." + strings.Repeat("A", 600) + "." + parts[2],
		"padded base64":  parts[0] + "." + parts[1] + "=." + parts[2],
		"signature only": parts[2],
	} {
		if id, err := s.Verify(tok); err == nil {
			t.Errorf("%s: accepted, names %q", name, id)
		}
	}
	var none *Signer
	if _, err := none.Verify(good); err == nil {
		t.Error("a nil Signer accepted a token")
	}
}

func TestNewSigner_NeedsALongHexKey(t *testing.T) {
	for _, k := range []string{"", "abc", "zz" + keyA[2:], keyA[:62]} {
		if _, err := NewSigner(k); err == nil {
			t.Errorf("key %q accepted", k)
		}
	}
	if _, err := NewSigner(" " + keyA + "\n"); err != nil {
		t.Errorf("surrounding space should be ignored: %v", err)
	}
}
