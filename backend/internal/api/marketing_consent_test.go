package api

import (
	"context"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/rahul/indifferent/backend/internal/marketingprefs"
	"github.com/rahul/indifferent/backend/internal/models"
)

// The sign-up routes carry the optional promotional email checkbox (#370).
// Absent, false or malformed values must never subscribe anyone.

func signupProfile(t *testing.T, db *memPasswordDB) map[string]dbtypes.AttributeValue {
	t.Helper()
	for _, item := range db.items {
		if strAttr(item, "SK") == "PROFILE" && strAttr(item, "email") != "" {
			return item
		}
	}
	t.Fatal("no profile was stored")
	return nil
}

func TestSignupRoute_MarketingConsent(t *testing.T) {
	cases := []struct {
		name   string
		extra  string
		status int
		want   bool
	}{
		{"ticked", `,"marketingConsent":true`, 201, true},
		{"unticked", `,"marketingConsent":false`, 201, false},
		{"absent", ``, 201, false},
		{"not a boolean", `,"marketingConsent":"yes"`, 400, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, db := newPasswordTestHandler()
			resp := postJSON(t, h, "/auth/signup", `{"email":"c@example.com","name":"C","password":"s3cret-pass"`+tc.extra+`}`)
			if resp.StatusCode != tc.status {
				t.Fatalf("status %d, want %d (body: %s)", resp.StatusCode, tc.status, resp.Body)
			}
			if tc.status != 201 {
				return
			}
			if got := marketingprefs.MaySend(signupProfile(t, db)); got != tc.want {
				t.Errorf("MaySend = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestGoogleCallback_ForwardsMarketingConsent(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want bool
	}{
		"ticked":   {`{"code":"abc","marketingConsent":true}`, true},
		"unticked": {`{"code":"abc","marketingConsent":false}`, false},
		"absent":   {`{"code":"abc"}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newTestHandler()
			mock := &mockAuthService{authenticateFunc: func(context.Context, string, string) (*models.AuthTokens, error) {
				return &models.AuthTokens{AccessToken: "a", RefreshToken: "r", ExpiresIn: 900}, nil
			}}
			h.AuthService = mock
			resp, err := h.HandleRequest(context.Background(), events.APIGatewayProxyRequest{
				HTTPMethod: "POST", Path: "/auth/google/callback", Body: tc.body,
			})
			if err != nil || resp.StatusCode != 200 {
				t.Fatalf("status %d err %v (body: %s)", resp.StatusCode, err, resp.Body)
			}
			if mock.gotOpts.MarketingConsent != tc.want {
				t.Errorf("MarketingConsent = %v, want %v", mock.gotOpts.MarketingConsent, tc.want)
			}
		})
	}
}
