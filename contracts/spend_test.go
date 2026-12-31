package contracts

import (
	"errors"
	"testing"
)

func TestSpendErrorsAreDistinct(t *testing.T) {
	all := []error{ErrSpendUnavailable, ErrSpendAccountNotFound, ErrSpendAccountPaused, ErrSpendBudgetExhausted, ErrSpendModelUnpriced, ErrSpendInvalid, ErrSpendReplayed}
	for i := range all {
		for j := range all {
			if i != j && errors.Is(all[i], all[j]) {
				t.Fatalf("spend sentinel errors %d and %d collide", i, j)
			}
		}
	}
}
