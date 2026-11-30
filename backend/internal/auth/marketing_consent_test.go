package auth

import (
	"context"
	"net/http"
	"testing"

	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/rahul/indifferent/backend/internal/marketingprefs"
)

// Promotional email is opt-in only (#370). These tests cover where consent is
// recorded at sign-up and, as much, where it must not be.

func googleSignInWith(t *testing.T, store *memoryDB, googleID, email string, opts SignupOptions) {
	t.Helper()
	tokenURL, userURL := googleOAuthServersVerified(t, googleID, email, true)
	svc := newGoogleAuthServiceWithURLs(testConfig(), store, &testHTTPClient{client: http.DefaultClient}, tokenURL, userURL)
	if _, err := svc.Authenticate(context.Background(), "code", "", opts); err != nil {
		t.Fatalf("google sign-in: %v", err)
	}
}

func googleProfile(store *memoryDB, googleID string) map[string]dbtypes.AttributeValue {
	return store.items[itemKey("USER#"+googleID, "PROFILE")]
}

func wantConsent(t *testing.T, p map[string]dbtypes.AttributeValue, consent bool, source string) {
	t.Helper()
	v, present := boolOf(p, marketingprefs.AttrConsent)
	if !present || v != consent {
		t.Errorf("%s = %v (present %v), want %v", marketingprefs.AttrConsent, v, present, consent)
	}
	if got := marketingprefs.MaySend(p); got != consent {
		t.Errorf("MaySend = %v, want %v", got, consent)
	}
	if got := strAttr(p, marketingprefs.AttrConsentSource); got != source {
		t.Errorf("%s = %q, want %q", marketingprefs.AttrConsentSource, got, source)
	}
	if consent && strAttr(p, marketingprefs.AttrConsentAt) == "" {
		t.Errorf("%s missing on an opted-in account", marketingprefs.AttrConsentAt)
	}
	if !consent && strAttr(p, marketingprefs.AttrConsentAt) != "" {
		t.Errorf("%s written without consent", marketingprefs.AttrConsentAt)
	}
}

func TestMarketingConsent_EmailSignupOptedIn(t *testing.T) {
	store := newMemoryDB()
	if _, err := testPasswordService(store).SignUpWithOptions(context.Background(), "yes@example.com", "Y", "correct-horse",
		SignupOptions{MarketingConsent: true}); err != nil {
		t.Fatal(err)
	}
	wantConsent(t, profileOf(t, store, "yes@example.com"), true, marketingprefs.SourceSignupEmail)
}

func TestMarketingConsent_EmailSignupWithoutTheBoxIsNotSubscribed(t *testing.T) {
	store := newMemoryDB()
	if _, err := testPasswordService(store).SignUp(context.Background(), "no@example.com", "N", "correct-horse"); err != nil {
		t.Fatal(err)
	}
	p := profileOf(t, store, "no@example.com")
	wantConsent(t, p, false, "")
	if got := strAttr(p, marketingprefs.AttrStatus); got != marketingprefs.StatusNotSubscribed {
		t.Errorf("status = %q, want %q", got, marketingprefs.StatusNotSubscribed)
	}
}

func TestMarketingConsent_GoogleSignupOptedIn(t *testing.T) {
	store := newMemoryDB()
	googleSignInWith(t, store, "g-yes", "yes@gmail.com", SignupOptions{MarketingConsent: true})
	wantConsent(t, googleProfile(store, "g-yes"), true, marketingprefs.SourceSignupGoogle)
}

func TestMarketingConsent_GoogleSignupWithoutTheBoxIsNotSubscribed(t *testing.T) {
	store := newMemoryDB()
	googleSignInWith(t, store, "g-no", "no@gmail.com", SignupOptions{})
	wantConsent(t, googleProfile(store, "g-no"), false, "")
}

// A returning Google user who ticks the box (or whose browser sends it) gains
// no consent: only the sign-up that created the account counts.
func TestMarketingConsent_ReturningGoogleSignInDoesNotSubscribe(t *testing.T) {
	store := newMemoryDB()
	googleSignInWith(t, store, "g-back", "back@gmail.com", SignupOptions{})
	googleSignInWith(t, store, "g-back", "back@gmail.com", SignupOptions{MarketingConsent: true})
	wantConsent(t, googleProfile(store, "g-back"), false, "")
}

// The other way round, a returning sign-in without the box keeps the consent
// the account gave, with its original time and source.
func TestMarketingConsent_ReturningGoogleSignInKeepsEarlierConsent(t *testing.T) {
	store := newMemoryDB()
	googleSignInWith(t, store, "g-keep", "keep@gmail.com", SignupOptions{MarketingConsent: true})
	at := strAttr(googleProfile(store, "g-keep"), marketingprefs.AttrConsentAt)
	googleSignInWith(t, store, "g-keep", "keep@gmail.com", SignupOptions{})
	p := googleProfile(store, "g-keep")
	wantConsent(t, p, true, marketingprefs.SourceSignupGoogle)
	if got := strAttr(p, marketingprefs.AttrConsentAt); got != at {
		t.Errorf("consent time changed from %q to %q", at, got)
	}
}

// An account made before consent existed has no attributes. Signing in again,
// with or without the box, leaves it unsubscribed.
func TestMarketingConsent_LegacyGoogleAccountIsNotSubscribedOnReturn(t *testing.T) {
	store := newMemoryDB()
	store.items[itemKey("USER#g-old", "PROFILE")] = map[string]dbtypes.AttributeValue{
		"PK":        &dbtypes.AttributeValueMemberS{Value: "USER#g-old"},
		"SK":        &dbtypes.AttributeValueMemberS{Value: "PROFILE"},
		"email":     &dbtypes.AttributeValueMemberS{Value: "old@gmail.com"},
		"createdAt": &dbtypes.AttributeValueMemberS{Value: "2025-01-01T00:00:00Z"},
	}
	googleSignInWith(t, store, "g-old", "old@gmail.com", SignupOptions{MarketingConsent: true})
	p := googleProfile(store, "g-old")
	if _, present := p[marketingprefs.AttrConsent]; present {
		t.Errorf("a legacy account gained %s on sign-in", marketingprefs.AttrConsent)
	}
	if marketingprefs.MaySend(p) {
		t.Error("a legacy account became sendable")
	}
}

// A Google sign-in that opens an existing password account does not change
// that account's choice.
func TestMarketingConsent_GoogleSignInToAPasswordAccountDoesNotSubscribe(t *testing.T) {
	store := newMemoryDB()
	if _, err := testPasswordService(store).SignUp(context.Background(), "both@example.com", "B", "correct-horse"); err != nil {
		t.Fatal(err)
	}
	googleSignInWith(t, store, "g-both", "both@example.com", SignupOptions{MarketingConsent: true})
	wantConsent(t, profileOf(t, store, "both@example.com"), false, "")
	if p := googleProfile(store, "g-both"); p != nil {
		t.Errorf("a separate Google profile was created: %v", p)
	}
}
