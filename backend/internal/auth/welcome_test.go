package auth

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/rahul/indifferent/backend/internal/marketingprefs"
)

// The welcome sequence (#370) starts only for a new account that opted in, and
// only once its address is known to be its owner's.

type recordingWelcome struct {
	mu    sync.Mutex
	users []string
	err   error
}

func (r *recordingWelcome) ScheduleWelcome(_ context.Context, userID string, start time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Since(start) > time.Minute || time.Until(start) > time.Minute {
		panic("start is not now")
	}
	r.users = append(r.users, userID)
	return r.err
}

func googleSignInWelcome(t *testing.T, store *memoryDB, w WelcomeScheduler, googleID, email string, verified bool, opts SignupOptions) error {
	t.Helper()
	tokenURL, userURL := googleOAuthServersVerified(t, googleID, email, verified)
	cfg := testConfig()
	cfg.Welcome = w
	svc := newGoogleAuthServiceWithURLs(cfg, store, &testHTTPClient{client: http.DefaultClient}, tokenURL, userURL)
	_, err := svc.Authenticate(context.Background(), "code", "", opts)
	return err
}

func TestWelcome_NewGoogleAccountThatOptedInStartsAtSignUp(t *testing.T) {
	store, w := newMemoryDB(), &recordingWelcome{}
	if err := googleSignInWelcome(t, store, w, "g-1", "one@gmail.com", true, SignupOptions{MarketingConsent: true}); err != nil {
		t.Fatal(err)
	}
	if len(w.users) != 1 || w.users[0] != "g-1" {
		t.Fatalf("scheduled %v, want [g-1]", w.users)
	}
	// Signing in again schedules nothing more.
	if err := googleSignInWelcome(t, store, w, "g-1", "one@gmail.com", true, SignupOptions{MarketingConsent: true}); err != nil {
		t.Fatal(err)
	}
	if len(w.users) != 1 {
		t.Errorf("a returning sign-in scheduled again: %v", w.users)
	}
}

func TestWelcome_NotForGoogleAccountsWithoutConsentOrAConfirmedAddress(t *testing.T) {
	store, w := newMemoryDB(), &recordingWelcome{}
	if err := googleSignInWelcome(t, store, w, "g-no", "no@gmail.com", true, SignupOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := googleSignInWelcome(t, store, w, "g-unv", "unv@gmail.com", false, SignupOptions{MarketingConsent: true}); err != nil {
		t.Fatal(err)
	}
	if len(w.users) != 0 {
		t.Errorf("scheduled %v, want nothing", w.users)
	}
}

func TestWelcome_ASchedulingFailureDoesNotFailTheSignIn(t *testing.T) {
	store, w := newMemoryDB(), &recordingWelcome{err: errors.New("table missing")}
	if err := googleSignInWelcome(t, store, w, "g-2", "two@gmail.com", true, SignupOptions{MarketingConsent: true}); err != nil {
		t.Fatalf("sign-in failed: %v", err)
	}
}

func passwordWithWelcome(store *memoryDB, mailer *recordingVerificationMailer, w WelcomeScheduler) *PasswordAuthService {
	svc := passwordServiceWithVerifier(store, mailer)
	svc.Verifier.Welcome = w
	return svc
}

func TestWelcome_PasswordAccountStartsWhenTheAddressIsConfirmed(t *testing.T) {
	ctx := context.Background()
	store, mailer, w := newMemoryDB(), &recordingVerificationMailer{}, &recordingWelcome{}
	svc := passwordWithWelcome(store, mailer, w)
	if _, err := svc.SignUpWithOptions(ctx, "pw@example.com", "P", "correct-horse", SignupOptions{MarketingConsent: true}); err != nil {
		t.Fatal(err)
	}
	if len(w.users) != 0 {
		t.Fatalf("scheduled at sign-up, before the address was confirmed: %v", w.users)
	}
	if err := svc.Verifier.Verify(ctx, tokenFromLink(t, mailer.links[0])); err != nil {
		t.Fatal(err)
	}
	owner := strAttr(store.items[itemKey("EMAIL#pw@example.com", "PROFILE")], "userId")
	if len(w.users) != 1 || w.users[0] != owner {
		t.Errorf("scheduled %v, want [%s]", w.users, owner)
	}
}

func TestWelcome_NotForAConfirmedPasswordAccountWithoutSignUpConsent(t *testing.T) {
	ctx := context.Background()
	for name, setup := range map[string]func(p map[string]dbtypes.AttributeValue){
		"no consent": func(map[string]dbtypes.AttributeValue) {},
		"consent from Settings later": func(p map[string]dbtypes.AttributeValue) {
			for k, v := range marketingprefs.SignupAttributes(true, marketingprefs.SourceSettings, time.Now()) {
				p[k] = v
			}
		},
		"unsubscribed before confirming": func(p map[string]dbtypes.AttributeValue) {
			for k, v := range marketingprefs.SignupAttributes(true, marketingprefs.SourceSignupEmail, time.Now()) {
				p[k] = v
			}
			p[marketingprefs.AttrStatus] = &dbtypes.AttributeValueMemberS{Value: marketingprefs.StatusUnsubscribed}
		},
	} {
		t.Run(name, func(t *testing.T) {
			store, mailer, w := newMemoryDB(), &recordingVerificationMailer{}, &recordingWelcome{}
			svc := passwordWithWelcome(store, mailer, w)
			if _, err := svc.SignUp(ctx, "x@example.com", "X", "correct-horse"); err != nil {
				t.Fatal(err)
			}
			setup(profileOf(t, store, "x@example.com"))
			if err := svc.Verifier.Verify(ctx, tokenFromLink(t, mailer.links[0])); err != nil {
				t.Fatal(err)
			}
			if len(w.users) != 0 {
				t.Errorf("scheduled %v", w.users)
			}
		})
	}
}

// Someone types another person's address and ticks the box; the real owner
// then signs in with Google and takes the account over. The stranger's
// consent must not become the owner's.
func TestWelcome_AHandedOverAccountLosesTheStrangersConsent(t *testing.T) {
	ctx := context.Background()
	store, w := newMemoryDB(), &recordingWelcome{}
	svc := passwordServiceWithVerifier(store, &recordingVerificationMailer{})
	if _, err := svc.SignUpWithOptions(ctx, "owner@example.com", "Squatter", "squatters-password", SignupOptions{MarketingConsent: true}); err != nil {
		t.Fatal(err)
	}
	if err := googleSignInWelcome(t, store, w, "g-owner", "owner@example.com", true, SignupOptions{MarketingConsent: true}); err != nil {
		t.Fatal(err)
	}
	p := profileOf(t, store, "owner@example.com")
	if marketingprefs.MaySend(p) {
		t.Error("the stranger's consent survived the hand-over")
	}
	if _, ok := p[marketingprefs.AttrConsentAt]; ok {
		t.Error("the stranger's consent time survived the hand-over")
	}
	if len(w.users) != 0 {
		t.Errorf("a hand-over scheduled the welcome: %v", w.users)
	}
}
