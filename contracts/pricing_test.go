package contracts

import (
	"errors"
	"testing"
)

func TestPricingErrorsAreDistinct(t *testing.T) {
	if errors.Is(ErrModelUnpriced, ErrModelAmbiguous) || errors.Is(ErrModelAmbiguous, ErrPricingUnavailable) || errors.Is(ErrModelUnpriced, ErrPricingUnavailable) {
		t.Fatal("pricing sentinel errors must be distinct")
	}
}
