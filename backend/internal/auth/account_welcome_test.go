package auth

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
)

// Every new account gets one welcome email, with or without consent to product
// emails, once its address is known to be its owner's. Nobody gets it twice,
// and accounts that existed before get none.

type sentWelcome struct{ to, name string }

type recordingAccountWelcome struct {
	mu   sync.Mutex
	sent []sentWelcome
	err  error
}

func (r *recordingAccountWelcome) SendAccountWelcome(_ context.Context, to, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, sentWelcome{to, name})
	return r.err
}

func googleSignInBoth(t *testing.T, store *memoryDB, aw AccountWelcomer, w WelcomeScheduler, googleID, email string, verified bool, opts SignupOptions) error {
	t.Helper()
	tokenURL, userURL := googleOAuthServersVerified(t, googleID, email, verified)
	cfg := testConfig()
	cfg.Welcome = w
	cfg.AccountWelcome = aw
	svc := newGoogleAuthServiceWithURLs(cfg, store, &testHTTPClient{client: http.DefaultClient}, tokenURL, userURL)
	_, err := svc.Authenticate(context.Background(), "code", "", opts)
	return err
}

func TestAccountWelcome_EveryNewGoogleAccountGetsItOnce(t *testing.T) {
	for name, consent := range map[string]bool{"without consent": false, "with consent": true} {
		t.Run(name, func(t *testing.T) {
			store, aw, w := newMemoryDB(), &recordingAccountWelcome{}, &recordingWelcome{}
			for i := 0; i < 2; i++ {
				if err := googleSignInBoth(t, store, aw, w, "g-1", "one@gmail.com", true, SignupOptions{MarketingConsent: consent}); err != nil {
					t.Fatal(err)
				}
			}
			if len(aw.sent) != 1 || aw.sent[0] != (sentWelcome{"one@gmail.com", "G User"}) {
				t.Fatalf("sent %v, want one welcome to one@gmail.com", aw.sent)
			}
			if got := strAttr(profileOf(t, store, "one@gmail.com"), AttrWelcomeEmailAt); got == "" {
				t.Error("the profile does not record the welcome")
			}
			wantTips := 0
			if consent {
				wantTips = 1
			}
			if len(w.users) != wantTips {
				t.Errorf("tips scheduled for %v, want %d", w.users, wantTips)
			}
		})
	}
}

func TestAccountWelcome_NotForAnUnconfirmedGoogleAddress(t *testing.T) {
	store, aw := newMemoryDB(), &recordingAccountWelcome{}
	if err := googleSignInBoth(t, store, aw, nil, "g-unv", "unv@gmail.com", false, SignupOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(aw.sent) != 0 {
		t.Errorf("sent %v to an unconfirmed address", aw.sent)
	}
}

func TestAccountWelcome_NotForAnAccountThatAlreadyExisted(t *testing.T) {
	store, aw := newMemoryDB(), &recordingAccountWelcome{}
	seedUserItem(store, "g-old", "old@gmail.com", "Old User")
	if err := googleSignInBoth(t, store, aw, nil, "g-old", "old@gmail.com", true, SignupOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(aw.sent) != 0 {
		t.Errorf("an existing account got a welcome: %v", aw.sent)
	}
}

func TestAccountWelcome_ASendFailureDoesNotFailTheSignIn(t *testing.T) {
	store, aw := newMemoryDB(), &recordingAccountWelcome{err: errors.New("ses down")}
	if err := googleSignInBoth(t, store, aw, nil, "g-2", "two@gmail.com", true, SignupOptions{}); err != nil {
		t.Fatalf("sign-in failed: %v", err)
	}
	if len(aw.sent) != 1 {
		t.Fatalf("sent %v, want one attempt", aw.sent)
	}
}

func TestAccountWelcome_PasswordAccountGetsItWhenTheAddressIsConfirmed(t *testing.T) {
	for name, consent := range map[string]bool{"without consent": false, "with consent": true} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			store, mailer := newMemoryDB(), &recordingVerificationMailer{}
			aw, w := &recordingAccountWelcome{}, &recordingWelcome{}
			svc := passwordServiceWithVerifier(store, mailer)
			svc.Verifier.AccountWelcome = aw
			svc.Verifier.Welcome = w
			if _, err := svc.SignUpWithOptions(ctx, "pw@example.com", "Priya Shah", "correct-horse", SignupOptions{MarketingConsent: consent}); err != nil {
				t.Fatal(err)
			}
			if len(aw.sent) != 0 {
				t.Fatalf("sent before the address was confirmed: %v", aw.sent)
			}
			if err := svc.Verifier.Verify(ctx, tokenFromLink(t, mailer.links[0])); err != nil {
				t.Fatal(err)
			}
			if len(aw.sent) != 1 || aw.sent[0] != (sentWelcome{"pw@example.com", "Priya Shah"}) {
				t.Fatalf("sent %v, want one welcome to pw@example.com", aw.sent)
			}
			wantTips := 0
			if consent {
				wantTips = 1
			}
			if len(w.users) != wantTips {
				t.Errorf("tips scheduled for %v, want %d", w.users, wantTips)
			}
		})
	}
}

func TestAccountWelcome_TheClaimSendsItOnlyOnce(t *testing.T) {
	ctx := context.Background()
	store, aw := newMemoryDB(), &recordingAccountWelcome{}
	seedUserItem(store, "u-1", "u@example.com", "U")
	for i := 0; i < 3; i++ {
		sendAccountWelcome(ctx, store, "Users", aw, "u-1", "u@example.com", "U")
	}
	if len(aw.sent) != 1 {
		t.Errorf("sent %d times, want once", len(aw.sent))
	}
	// No profile: nothing is sent.
	sendAccountWelcome(ctx, store, "Users", aw, "u-missing", "m@example.com", "M")
	if len(aw.sent) != 1 {
		t.Errorf("sent for an account with no profile: %v", aw.sent)
	}
}
