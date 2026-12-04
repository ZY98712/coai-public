package auth

import (
	"fmt"
	"testing"
)

// TestQuotaErrorsAreTyped: balance and key-quota refusals can be told apart
// from other refusals (the Messages API answers them with 402), and keep
// their user-facing text.
func TestQuotaErrorsAreTyped(t *testing.T) {
	for _, err := range []error{
		estimatedCostError("claude-opus-5-5", 27.6, 5),
		tokenQuotaError("claude-opus-5-5", 27.6),
		fmt.Errorf("hold: %w", estimatedCostError("m", 1, 0)),
	} {
		if !IsQuotaError(err) {
			t.Fatalf("not a quota error: %v", err)
		}
	}
	if got := estimatedCostError("claude-opus-5-5", 27.6, 5).Error(); got != fmt.Sprintf(ErrEstimatedCost, float32(27.6), float32(5), "claude-opus-5-5") {
		t.Fatalf("message changed: %s", got)
	}
	for _, err := range []error{
		fmt.Errorf(ErrNotSetPrice, "m"),
		fmt.Errorf(ErrNotAuthenticated, "m"),
		ErrTokenDisabled,
	} {
		if IsQuotaError(err) {
			t.Fatalf("must not be a quota error: %v", err)
		}
	}
}
