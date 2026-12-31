package llmgateway

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/octarq-org/octarq-plugins/contracts"
	"github.com/octarq-org/octarq/server/plugin"
)

type spendAuthContextKey struct{}

func withSpendAccount(ctx context.Context, acct *contracts.SpendAccountAuth) context.Context {
	ctx = plugin.WithOrgID(ctx, acct.OrgID)
	return context.WithValue(ctx, spendAuthContextKey{}, acct)
}

func spendAccountFromContext(ctx context.Context) *contracts.SpendAccountAuth {
	acct, _ := ctx.Value(spendAuthContextKey{}).(*contracts.SpendAccountAuth)
	return acct
}

func (p *Plugin) spendLedger() contracts.SpendLedger {
	if p == nil || p.pctx == nil {
		return nil
	}
	ledger, ok := plugin.LookupAs[contracts.SpendLedger](p.pctx, contracts.ServiceSpendLedger)
	if !ok {
		return nil
	}
	return ledger
}

func (p *Plugin) recordSpend(parent context.Context, orgID uint, spend contracts.TurnSpend) {
	ledger := p.spendLedger()
	if ledger == nil {
		slog.WarnContext(parent, "llmgateway: no spend ledger to record a turn", "org", orgID, "turn", spend.TurnID)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), spendWriteTimeout)
	defer cancel()
	if _, err := ledger.RecordSpend(ctx, orgID, spend); err != nil {
		slog.WarnContext(ctx, "llmgateway: record spend failed",
			"org", orgID, "account", spend.AccountID, "turn", spend.TurnID, "error", err)
	}
}

func modelRefused(acct *contracts.SpendAccountAuth, model string) bool {
	return acct != nil && len(acct.AllowedModels) > 0 && !isModelAllowed(strings.TrimSpace(model), acct.AllowedModels)
}

type billingRefusal struct {
	status  int
	message string
}

func billingRefusalFor(err error) billingRefusal {
	switch {
	case errors.Is(err, contracts.ErrSpendModelUnpriced),
		errors.Is(err, contracts.ErrModelUnpriced),
		errors.Is(err, contracts.ErrPricingUnavailable):
		return billingRefusal{http.StatusBadRequest, "The pricing dataset has no price for this model. Choose another model."}
	case errors.Is(err, contracts.ErrSpendAccountPaused), errors.Is(err, contracts.ErrSpendBudgetExhausted):
		return billingRefusal{http.StatusPaymentRequired, "The spend account is paused or has exhausted its budget."}
	case errors.Is(err, contracts.ErrSpendAccountNotFound):
		return billingRefusal{http.StatusNotFound, "The spend account does not exist in this workspace."}
	case errors.Is(err, contracts.ErrSpendUnavailable):
		return billingRefusal{http.StatusConflict, "This build has no spend ledger."}
	default:
		return billingRefusal{http.StatusInternalServerError, "The gateway cannot check the account budget. Retry the request."}
	}
}

func billingErrorType(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "invalid_request_error"
	case http.StatusPaymentRequired, http.StatusConflict:
		return "billing_error"
	case http.StatusForbidden:
		return "permission_error"
	case http.StatusNotFound:
		return "not_found_error"
	default:
		return "server_error"
	}
}

func buildTurnSpend(acct *contracts.SpendAccountAuth, model, turnID string, n normalizedUsage) contracts.TurnSpend {
	return contracts.TurnSpend{
		AccountID:        acct.AccountID,
		Model:            model,
		InputTokens:      n.Input,
		OutputTokens:     n.Output,
		ReasoningTokens:  n.Reasoning,
		CacheReadTokens:  n.CacheRead,
		CacheWriteTokens: n.CacheWrite,
		Source:           spendSourceProxy,
		TurnID:           gatewayTurnID(turnID),
	}
}
