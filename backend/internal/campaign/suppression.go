package campaign

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	sestypes "github.com/aws/aws-sdk-go-v2/service/sesv2/types"
)

// SESSuppressionAPI is the part of the SES v2 client SESSuppression uses.
type SESSuppressionAPI interface {
	GetSuppressedDestination(ctx context.Context, params *sesv2.GetSuppressedDestinationInput, optFns ...func(*sesv2.Options)) (*sesv2.GetSuppressedDestinationOutput, error)
}

// SESSuppression checks the account-level SES suppression list. SES adds an
// address there by itself after a hard bounce or a complaint, when the
// configuration set suppresses those reasons (deploy/setup-campaigns.sh does).
// Checking before sending keeps such addresses from costing a send at all.
type SESSuppression struct {
	Client SESSuppressionAPI
}

// Suppressed implements SuppressionChecker.
func (s SESSuppression) Suppressed(ctx context.Context, email string) (bool, error) {
	_, err := s.Client.GetSuppressedDestination(ctx, &sesv2.GetSuppressedDestinationInput{
		EmailAddress: aws.String(email),
	})
	if err == nil {
		return true, nil
	}
	var notFound *sestypes.NotFoundException
	if errors.As(err, &notFound) {
		return false, nil
	}
	return false, err
}
