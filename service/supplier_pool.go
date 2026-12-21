package service

import (
	"errors"
	"fmt"
	"math/rand"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
)

var ErrSupplierPoolNoAccount = errors.New("no available supplier pool account")

type SupplierPoolPick struct {
	AccountID int
	APIKey    string
	ProxyURL  string
	Priority  int
}

// PickSupplierAccount selects one healthy approved account that is bound to a
// channel. Accounts already attempted for this request are skipped so retries
// move to another upstream account instead of replaying the same failure.
func PickSupplierAccount(channelID int, attempted []int) (*SupplierPoolPick, error) {
	bindings, err := model.ListSupplierPoolAccounts(channelID)
	if err != nil {
		return nil, err
	}
	now := common.GetTimestamp()
	attemptedSet := make(map[int]bool, len(attempted))
	for _, id := range attempted {
		attemptedSet[id] = true
	}
	candidates := make([]SupplierPoolPick, 0, len(bindings))
	for _, binding := range bindings {
		if !binding.Enabled || attemptedSet[binding.AccountId] {
			continue
		}
		if binding.CooldownUntil > now {
			continue
		}
		account, err := model.GetSupplierAccountByID(binding.AccountId)
		if err != nil {
			continue
		}
		if account.Status != model.SupplierAccountStatusActive || account.ReviewStatus != model.SupplierReviewStatusApproved {
			continue
		}
		if account.CooldownUntil > now {
			continue
		}
		key, err := model.DecryptSupplierSecret(account.CredentialCipher)
		if err != nil || key == "" {
			continue
		}
		proxyURL, err := model.DecryptSupplierSecret(account.ProxyURL)
		if err != nil {
			proxyURL = ""
		}
		candidates = append(candidates, SupplierPoolPick{
			AccountID: account.Id,
			APIKey:    key,
			ProxyURL:  strings.TrimSpace(proxyURL),
			Priority:  binding.Priority,
		})
	}
	if len(candidates) == 0 {
		return nil, ErrSupplierPoolNoAccount
	}
	bestPriority := candidates[0].Priority
	for _, candidate := range candidates[1:] {
		if candidate.Priority > bestPriority {
			bestPriority = candidate.Priority
		}
	}
	best := make([]SupplierPoolPick, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.Priority == bestPriority {
			best = append(best, candidate)
		}
	}
	pick := best[rand.Intn(len(best))]
	return &pick, nil
}

func MarkSupplierAccountFailure(accountID int, statusCode int) {
	now := common.GetTimestamp()
	updates := map[string]any{
		"last_checked_at":      now,
		"consecutive_failures": gorm.Expr("consecutive_failures + 1"),
	}
	switch {
	case statusCode == 401 || statusCode == 403:
		updates["status"] = model.SupplierAccountStatusInvalid
		updates["last_error"] = "upstream authentication failed"
	case statusCode == 429 || statusCode >= 500:
		updates["status"] = model.SupplierAccountStatusCooldown
		updates["cooldown_until"] = now + 60
		updates["last_error"] = fmt.Sprintf("upstream returned status %d", statusCode)
	default:
		updates["last_error"] = fmt.Sprintf("upstream returned status %d", statusCode)
	}
	if err := model.UpdateSupplierAccountByID(accountID, updates); err != nil {
		common.SysError(fmt.Sprintf("update supplier account failure: %v", err))
	}
	if err := model.UpdateSupplierPoolAccountCooldown(accountID, updates); err != nil {
		common.SysError(fmt.Sprintf("update supplier pool account cooldown: %v", err))
	}
}

func MarkSupplierAccountSuccess(accountID int) {
	now := common.GetTimestamp()
	updates := map[string]any{
		"status":               model.SupplierAccountStatusActive,
		"cooldown_until":       0,
		"consecutive_failures": 0,
		"last_error":           "",
		"last_checked_at":      now,
	}
	if err := model.UpdateSupplierAccountByID(accountID, updates); err != nil {
		common.SysError(fmt.Sprintf("update supplier account success: %v", err))
	}
	if err := model.ClearSupplierPoolAccountCooldown(accountID); err != nil {
		common.SysError(fmt.Sprintf("clear supplier pool account cooldown: %v", err))
	}
}
