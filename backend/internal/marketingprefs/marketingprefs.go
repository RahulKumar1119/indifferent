// Package marketingprefs holds the promotional email consent stored on a
// user's profile item (users table, PK=USER#<id>, SK=PROFILE) and the rule for
// whether that profile may receive promotional email (#370).
//
// Promotional email is opt-in only. Consent is recorded once, at sign-up, from
// an unchecked checkbox; an account that has no consent attributes (every
// account made before this existed) has not consented. Transactional email
// (verification, job notifications) does not depend on anything here.
//
// The API writes these attributes and the campaign workers read them, so both
// share this package and agree on the defaults.
package marketingprefs

import (
	"time"

	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// Attribute names on the profile item.
const (
	AttrConsent        = "marketingConsent"
	AttrConsentAt      = "marketingConsentAt"
	AttrConsentSource  = "marketingConsentSource"
	AttrStatus         = "marketingStatus"
	AttrUnsubscribedAt = "marketingUnsubscribedAt"
)

// Values of AttrStatus.
const (
	// StatusSubscribed: the person ticked the box and has not unsubscribed.
	StatusSubscribed = "subscribed"
	// StatusNotSubscribed: the person signed up without ticking the box.
	StatusNotSubscribed = "not_subscribed"
	// StatusUnsubscribed: the person consented once and later withdrew.
	StatusUnsubscribed = "unsubscribed"
)

// Values of AttrConsentSource: where the consent was given.
const (
	SourceSignupEmail  = "signup_email"
	SourceSignupGoogle = "signup_google"
)

// SignupAttributes returns the attributes to write on a profile created by a
// sign-up. consented is the state of the checkbox; source is one of the Source
// constants. Without consent only the "no" is recorded, with no timestamp or
// source, so nothing suggests a consent that was never given.
func SignupAttributes(consented bool, source string, now time.Time) map[string]dbtypes.AttributeValue {
	if !consented {
		return map[string]dbtypes.AttributeValue{
			AttrConsent: &dbtypes.AttributeValueMemberBOOL{Value: false},
			AttrStatus:  &dbtypes.AttributeValueMemberS{Value: StatusNotSubscribed},
		}
	}
	return map[string]dbtypes.AttributeValue{
		AttrConsent:       &dbtypes.AttributeValueMemberBOOL{Value: true},
		AttrConsentAt:     &dbtypes.AttributeValueMemberS{Value: now.UTC().Format(time.RFC3339)},
		AttrConsentSource: &dbtypes.AttributeValueMemberS{Value: source},
		AttrStatus:        &dbtypes.AttributeValueMemberS{Value: StatusSubscribed},
	}
}

// MaySend reports whether promotional email may go to this profile. It needs
// both an explicit true consent and the subscribed status; anything missing,
// malformed or different means no.
func MaySend(item map[string]dbtypes.AttributeValue) bool {
	consent, ok := item[AttrConsent].(*dbtypes.AttributeValueMemberBOOL)
	if !ok || !consent.Value {
		return false
	}
	status, ok := item[AttrStatus].(*dbtypes.AttributeValueMemberS)
	return ok && status.Value == StatusSubscribed
}
