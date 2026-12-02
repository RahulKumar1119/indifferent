package marketingprefs

import (
	"testing"
	"time"

	dbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func TestSignupAttributes_OptedIn(t *testing.T) {
	now := time.Date(2026, 11, 20, 10, 30, 0, 0, time.FixedZone("IST", 5*3600+1800))
	got := SignupAttributes(true, SourceSignupGoogle, now)
	if v, ok := got[AttrConsent].(*dbtypes.AttributeValueMemberBOOL); !ok || !v.Value {
		t.Errorf("consent = %#v, want BOOL true", got[AttrConsent])
	}
	if v, ok := got[AttrConsentAt].(*dbtypes.AttributeValueMemberS); !ok || v.Value != "2026-11-20T05:00:00Z" {
		t.Errorf("consentAt = %#v, want the UTC time", got[AttrConsentAt])
	}
	if v, ok := got[AttrConsentSource].(*dbtypes.AttributeValueMemberS); !ok || v.Value != SourceSignupGoogle {
		t.Errorf("source = %#v", got[AttrConsentSource])
	}
	if v, ok := got[AttrStatus].(*dbtypes.AttributeValueMemberS); !ok || v.Value != StatusSubscribed {
		t.Errorf("status = %#v", got[AttrStatus])
	}
	if _, ok := got[AttrUnsubscribedAt]; ok {
		t.Error("a new sign-up must not carry an unsubscribe time")
	}
	if !MaySend(got) {
		t.Error("an opted-in sign-up must be sendable")
	}
}

func TestSignupAttributes_OptedOutRecordsOnlyTheNo(t *testing.T) {
	got := SignupAttributes(false, SourceSignupEmail, time.Now())
	if v, ok := got[AttrConsent].(*dbtypes.AttributeValueMemberBOOL); !ok || v.Value {
		t.Errorf("consent = %#v, want BOOL false", got[AttrConsent])
	}
	if v, ok := got[AttrStatus].(*dbtypes.AttributeValueMemberS); !ok || v.Value != StatusNotSubscribed {
		t.Errorf("status = %#v", got[AttrStatus])
	}
	for _, k := range []string{AttrConsentAt, AttrConsentSource, AttrUnsubscribedAt} {
		if _, ok := got[k]; ok {
			t.Errorf("%s written without consent", k)
		}
	}
	if MaySend(got) {
		t.Error("an opted-out sign-up must not be sendable")
	}
}

func TestMaySend_DefaultsToNo(t *testing.T) {
	cases := map[string]map[string]dbtypes.AttributeValue{
		"legacy account, no attributes": {"email": &dbtypes.AttributeValueMemberS{Value: "a@b.c"}},
		"nil item":                      nil,
		"consent without status": {
			AttrConsent: &dbtypes.AttributeValueMemberBOOL{Value: true},
		},
		"status without consent": {
			AttrStatus: &dbtypes.AttributeValueMemberS{Value: StatusSubscribed},
		},
		"consent stored as a string": {
			AttrConsent: &dbtypes.AttributeValueMemberS{Value: "true"},
			AttrStatus:  &dbtypes.AttributeValueMemberS{Value: StatusSubscribed},
		},
		"unsubscribed": {
			AttrConsent: &dbtypes.AttributeValueMemberBOOL{Value: true},
			AttrStatus:  &dbtypes.AttributeValueMemberS{Value: StatusUnsubscribed},
		},
	}
	for name, item := range cases {
		if MaySend(item) {
			t.Errorf("%s: MaySend = true, want false", name)
		}
	}
}
