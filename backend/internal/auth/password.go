package auth

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/mail"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/rahul/indifferent/backend/internal/marketingprefs"
	"github.com/rahul/indifferent/backend/internal/models"
)

// minPasswordLength is the minimum accepted password size. bcrypt silently
// truncates past maxBcryptPasswordBytes, so longer input is rejected instead.
const (
	minPasswordLength      = 8
	maxBcryptPasswordBytes = 72
)

// ErrEmailTaken is returned on signup when the address is already registered.
var ErrEmailTaken = fmt.Errorf("email already registered")

// ErrInvalidCredentials is the single error used for every login failure
// (unknown email, bad password) so callers cannot enumerate accounts.
var ErrInvalidCredentials = fmt.Errorf("invalid email or password")

// dummyPasswordHash is a bcrypt hash, at the cost sign-up uses, of a random
// secret that was thrown away. Login compares against it when there is nothing
// real to compare with so that every failed attempt costs the same time. It
// matches no password anyone can supply.
const dummyPasswordHash = "$2a$10$D.aeQ3/dDsIl8nDsxYIUneXHwdiGjy2JKHVE/01x6hm/uBfn6OadK"

// noSuchUserID is a user id that is never issued (ids are UUIDs); the second
// read of a login for an unknown address is made against it.
const noSuchUserID = "no-such-user"

// comparePasswordHash is bcrypt's compare; tests replace it to count calls.
var comparePasswordHash = bcrypt.CompareHashAndPassword

// PasswordAuthService provides email/password signup and login backed by the
// same users table and session model as Google OAuth: sessions it creates are
// refreshable through JWTService.RefreshToken without further changes.
type PasswordAuthService struct {
	DB           DynamoDBClient
	JWT          *JWTService
	UsersTable   string
	SessionTable string
	// Verifier mails the confirmation link after sign-up. Nil sends nothing and
	// leaves the account unconfirmed.
	Verifier *EmailVerifier
	// Signups tells the site owner about each new account (#297). Nil does nothing.
	Signups *SignupAlerter
}

// NewPasswordAuthService builds a PasswordAuthService sharing the JWT service
// used for token issuance and rotation.
func NewPasswordAuthService(db DynamoDBClient, jwt *JWTService, usersTable, sessionTable string) *PasswordAuthService {
	return &PasswordAuthService{DB: db, JWT: jwt, UsersTable: usersTable, SessionTable: sessionTable}
}

// normalizeEmail trims and lowercases an address so lookup and uniqueness are
// case-insensitive.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// validateCredentials enforces email shape and password bounds before any I/O.
func validateCredentials(email, password string) error {
	if _, err := mail.ParseAddress(normalizeEmail(email)); err != nil {
		return fmt.Errorf("invalid email address")
	}
	if len(password) < minPasswordLength {
		return fmt.Errorf("password must be at least %d characters", minPasswordLength)
	}
	if len(password) > maxBcryptPasswordBytes {
		return fmt.Errorf("password must be at most %d characters", maxBcryptPasswordBytes)
	}
	return checkPasswordStrength(email, password)
}

// userKey returns the primary key of a user profile item.
func userKey(userID string) map[string]dbtypes.AttributeValue {
	return map[string]dbtypes.AttributeValue{
		"PK": &dbtypes.AttributeValueMemberS{Value: "USER#" + userID},
		"SK": &dbtypes.AttributeValueMemberS{Value: "PROFILE"},
	}
}

// emailKey returns the primary key of the email→userId index item.
func emailKey(email string) map[string]dbtypes.AttributeValue {
	return map[string]dbtypes.AttributeValue{
		"PK": &dbtypes.AttributeValueMemberS{Value: "EMAIL#" + normalizeEmail(email)},
		"SK": &dbtypes.AttributeValueMemberS{Value: "PROFILE"},
	}
}

// SignupOptions are the choices a person makes on the sign-up form besides
// their credentials. The zero value is the default: no promotional email.
type SignupOptions struct {
	// MarketingConsent is the state of the optional, unchecked-by-default
	// "email me product tips" checkbox (#370). It only applies to an account
	// this sign-up creates; an existing account is never subscribed by it.
	MarketingConsent bool
}

// SignUp registers a new email/password user, creates a session family, and
// returns the initial token pair (same shape as Google login). The account is
// not subscribed to promotional email; see SignUpWithOptions.
func (s *PasswordAuthService) SignUp(ctx context.Context, email, name, password string) (*models.AuthTokens, error) {
	return s.SignUpWithOptions(ctx, email, name, password, SignupOptions{})
}

// SignUpWithOptions is SignUp with the sign-up form's other choices.
func (s *PasswordAuthService) SignUpWithOptions(ctx context.Context, email, name, password string, opts SignupOptions) (*models.AuthTokens, error) {
	email = normalizeEmail(email)
	if err := validateCredentials(email, password); err != nil {
		return nil, err
	}
	return s.signUp(ctx, email, name, password, opts, true)
}

func (s *PasswordAuthService) signUp(ctx context.Context, email, name, password string, opts SignupOptions, allowRepair bool) (*models.AuthTokens, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	userID := uuid.New().String()
	nowTime := time.Now()
	now := nowTime.UTC().Format(time.RFC3339)

	// Reserve the address first so a duplicate signup fails fast even if the
	// profile write below has not happened yet.
	idxKey := emailKey(email)
	if _, err := s.DB.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           aws.String(s.UsersTable),
		Item:                map[string]dbtypes.AttributeValue{"PK": idxKey["PK"], "SK": idxKey["SK"], "userId": &dbtypes.AttributeValueMemberS{Value: userID}},
		ConditionExpression: aws.String("attribute_not_exists(PK)"),
	}); err != nil {
		var condFailed *dbtypes.ConditionalCheckFailedException
		if errors.As(err, &condFailed) {
			// Possibly an orphan reservation (crashed signup left EMAIL#
			// without a profile): verify and repair once, then retry. A
			// live mapping still reports taken.
			if allowRepair && s.repairOrphanEmail(ctx, email) {
				return s.signUp(ctx, email, name, password, opts, false)
			}
			return nil, ErrEmailTaken
		}
		return nil, fmt.Errorf("reserve email: %w", err)
	}

	profile := map[string]dbtypes.AttributeValue{
		"PK":           userKey(userID)["PK"],
		"SK":           userKey(userID)["SK"],
		"email":        &dbtypes.AttributeValueMemberS{Value: email},
		"name":         &dbtypes.AttributeValueMemberS{Value: name},
		"passwordHash": &dbtypes.AttributeValueMemberS{Value: string(hash)},
		"createdAt":    &dbtypes.AttributeValueMemberS{Value: now},
	}
	for k, v := range marketingprefs.SignupAttributes(opts.MarketingConsent, marketingprefs.SourceSignupEmail, nowTime) {
		profile[k] = v
	}
	if s.Verifier != nil {
		// Nobody has shown they own this address yet. Costly actions wait for
		// the link in the confirmation email (see EmailVerifier). Without a
		// verifier there is nothing to confirm with, so the mark is not written
		// and the account is not held back.
		profile["emailVerified"] = &dbtypes.AttributeValueMemberBOOL{Value: false}
	}
	if _, err := s.DB.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(s.UsersTable),
		Item:      profile,
	}); err != nil {
		// Best effort rollback of the reservation; the next signup retry
		// surfaces ErrEmailTaken only if this delete also failed.
		_, _ = s.DB.DeleteItem(ctx, &dynamodb.DeleteItemInput{
			TableName: aws.String(s.UsersTable),
			Key:       emailKey(email),
		})
		return nil, fmt.Errorf("store user: %w", err)
	}

	tokens, err := s.issueTokens(ctx, userID, email)
	if err != nil {
		return nil, err
	}
	// Best effort: the account exists and works for everything except the costly
	// actions either way, and the person can ask for the email again.
	if s.Verifier != nil {
		if err := s.Verifier.Send(ctx, userID, email); err != nil {
			log.Printf("verification_email_failed err=%v", err)
		}
	}
	s.Signups.newAccount(ctx, name, email, "email")
	return tokens, nil
}

// repairOrphanEmail removes an EMAIL# reservation that points at a missing
// profile (crashed signup), returning true when a signup retry is safe.
func (s *PasswordAuthService) repairOrphanEmail(ctx context.Context, email string) bool {
	idx, err := s.DB.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(s.UsersTable),
		Key:            emailKey(email),
		ConsistentRead: aws.Bool(true),
	})
	if err != nil || idx.Item == nil {
		return false
	}
	userID := extractStringAttr(idx.Item, "userId")
	if userID == "" {
		return false
	}
	profile, err := s.DB.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(s.UsersTable),
		Key:            userKey(userID),
		ConsistentRead: aws.Bool(true),
	})
	if err != nil || profile.Item != nil {
		return false
	}
	_, err = s.DB.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(s.UsersTable),
		Key:       emailKey(email),
	})
	return err == nil
}

// Login verifies an email/password pair and returns a fresh token pair. The
// error is identical for unknown addresses and wrong passwords.
func (s *PasswordAuthService) Login(ctx context.Context, email, password string) (*models.AuthTokens, error) {
	email = normalizeEmail(email)
	if strings.TrimSpace(email) == "" || password == "" {
		return nil, ErrInvalidCredentials
	}

	// Counted for unknown addresses too, so the limit does not reveal which
	// addresses have an account.
	if retryAfter, ok := s.countLoginAttempt(ctx, email); !ok {
		return nil, &TooManyAttemptsError{RetryAfter: retryAfter}
	}

	// Every attempt does the same work whatever the address turns out to be:
	// two reads and one bcrypt compare. Without that, an unknown address would
	// answer in a few milliseconds and a known one after a bcrypt compare of
	// about sixty, which tells an attacker which addresses have accounts (SEC-11).
	// Where there is no account, no password hash, or the profile is missing, the
	// reads still happen (the second against a key that cannot exist) and the
	// compare runs against a fixed hash nobody holds the password to.
	idx, err := s.DB.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(s.UsersTable),
		Key:            emailKey(email),
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return nil, fmt.Errorf("lookup user: %w", err)
	}
	userID := ""
	if idx.Item != nil {
		userID = extractStringAttr(idx.Item, "userId")
	}
	profileKey := userKey(userID)
	if userID == "" {
		profileKey = userKey(noSuchUserID)
	}
	profile, err := s.DB.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(s.UsersTable),
		Key:            profileKey,
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return nil, fmt.Errorf("lookup user: %w", err)
	}

	hash := dummyPasswordHash
	hasPassword := false
	if userID != "" && profile.Item != nil {
		// An OAuth-only account (e.g. Gmail sign-up) has no password hash.
		if stored, ok := profile.Item["passwordHash"].(*dbtypes.AttributeValueMemberS); ok && stored.Value != "" {
			hash = stored.Value
			hasPassword = true
		}
	}
	compareErr := comparePasswordHash([]byte(hash), []byte(password))
	if !hasPassword || compareErr != nil {
		return nil, ErrInvalidCredentials
	}

	s.clearLoginAttempts(ctx, email)
	return s.issueTokens(ctx, userID, email)
}

// issueTokens mints an access token plus a fresh session family for the user.
func (s *PasswordAuthService) issueTokens(ctx context.Context, userID, email string) (*models.AuthTokens, error) {
	accessToken, err := s.JWT.GenerateAccessToken(userID, email)
	if err != nil {
		return nil, fmt.Errorf("generate access token: %w", err)
	}
	refreshToken, err := s.JWT.createSessionWithFamily(ctx, userID, email, uuid.New().String(), time.Now().UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	return &models.AuthTokens{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    int64(AccessTokenTTL.Seconds()),
	}, nil
}
