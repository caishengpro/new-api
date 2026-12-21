package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

type supplierImportRequest struct {
	Content string `json:"content"`
}

type supplierCreateTokenRequest struct {
	Name     string `json:"name"`
	AllowIPs string `json:"allow_ips"`
	Days     int    `json:"days"`
}

type supplierReviewRequest struct {
	Action    string `json:"action"`
	ChannelID int    `json:"channel_id"`
}

func GetSupplierConfig(c *gin.Context) {
	common.ApiSuccess(c, gin.H{
		"vendors":       []string{"openai", "anthropic", "gemini", "openrouter", "bedrock", "azure"},
		"import_format": "plain API keys, JSON array, or supplier JSON envelope",
	})
}

func ListSupplierAccounts(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	accounts, total, err := model.ListSupplierAccounts(c.GetInt("id"), limit, offset)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	public := make([]model.SupplierAccount, 0, len(accounts))
	for _, account := range accounts {
		public = append(public, account.Public())
	}
	common.ApiSuccess(c, gin.H{"items": public, "total": total})
}

func GetSupplierAccount(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	account, err := model.GetSupplierAccount(c.GetInt("id"), id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, account.Public())
}

func DeleteSupplierAccount(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.DeleteSupplierAccount(c.GetInt("id"), id); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func ImportSupplierAccounts(c *gin.Context) {
	var req supplierImportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	input, err := service.ParseSupplierImport(req.Content)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	vendor := strings.ToLower(strings.TrimSpace(input.Vendor))
	if vendor == "" {
		vendor = model.SupplierCredentialTypeAPIKey
	}
	ownerID := c.GetInt("id")
	now := common.GetTimestamp()
	batch := &model.SupplierBatch{
		OwnerUserId: ownerID,
		SourceType:  "api_key_import",
		Vendor:      vendor,
		Total:       len(input.Accounts),
		CreatedAt:   now,
	}
	results := make([]service.SupplierImportItemResult, 0, len(input.Accounts))
	for _, item := range input.Accounts {
		key := service.NormalizeSupplierAPIKey(item.APIKey)
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = item.Email
		}
		if name == "" && len(key) > 12 {
			name = "key-" + key[len(key)-8:]
		}
		if key == "" {
			batch.Failed++
			results = append(results, service.SupplierImportItemResult{Name: name, Status: "failed", Message: "empty API key"})
			continue
		}
		proxyURL := strings.TrimSpace(item.ProxyURL)
		if proxyURL == "" {
			proxyURL = strings.TrimSpace(input.Default.ProxyURL)
		}
		proxyCipher, err := model.EncryptSupplierSecret(proxyURL)
		if err != nil {
			batch.Failed++
			results = append(results, service.SupplierImportItemResult{Name: name, Status: "failed", Message: "encrypt proxy failed"})
			continue
		}
		credential, err := model.EncryptSupplierSecret(key)
		if err != nil {
			batch.Failed++
			results = append(results, service.SupplierImportItemResult{Name: name, Status: "failed", Message: "encrypt credential failed"})
			continue
		}
		group := strings.TrimSpace(item.Group)
		if group == "" {
			group = strings.TrimSpace(input.Default.Group)
		}
		if group == "" {
			group = "default"
		}
		modelsValue := ""
		if len(item.Models) > 0 {
			modelsValue = strings.Join(item.Models, ",")
		} else {
			modelsValue = strings.Join(input.Default.Models, ",")
		}
		account := model.SupplierAccount{
			OwnerUserId:      ownerID,
			CredentialType:   model.SupplierCredentialTypeAPIKey,
			Vendor:           vendor,
			Name:             name,
			IdentityKey:      service.SupplierAccountIdentity(vendor, key),
			Status:           model.SupplierAccountStatusPending,
			ReviewStatus:     model.SupplierReviewStatusPending,
			Models:           modelsValue,
			Group:            group,
			ProxyURL:         proxyCipher,
			CredentialCipher: credential,
			BatchId:          batch.Id,
			CreatedAt:        now,
			UpdatedAt:        now,
		}
		if err := model.CreateSupplierAccount(&account); err != nil {
			if isDuplicateSupplierAccount(err) {
				results = append(results, service.SupplierImportItemResult{Name: name, Status: "duplicate"})
				continue
			}
			batch.Failed++
			results = append(results, service.SupplierImportItemResult{Name: name, Status: "failed", Message: "save account failed"})
			continue
		}
		batch.Success++
		results = append(results, service.SupplierImportItemResult{Name: name, Status: "created"})
	}
	resultJSON, err := common.Marshal(results)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	batch.ResultJSON = string(resultJSON)
	if err := model.CreateSupplierBatch(batch); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, common.NewMessage("Supplier accounts imported", map[string]any{
		"success": batch.Success,
		"failed":  batch.Failed,
	}))
}

func isDuplicateSupplierAccount(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique") || strings.Contains(message, "duplicate")
}

func ListSupplierTokens(c *gin.Context) {
	tokens, err := model.ListSupplierAPITokens(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, tokens)
}

func CreateSupplierToken(c *gin.Context) {
	var req supplierCreateTokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		c.Status(http.StatusBadRequest)
		common.ApiErrorMsg(c, "name is required")
		return
	}
	raw, hash, hint := model.NewSupplierToken()
	if raw == "" {
		c.Status(http.StatusInternalServerError)
		common.ApiErrorMsg(c, "failed to generate token")
		return
	}
	expiresAt := int64(0)
	if req.Days > 0 {
		expiresAt = time.Now().AddDate(0, 0, req.Days).Unix()
	}
	token := &model.SupplierAPIToken{
		OwnerUserId: c.GetInt("id"),
		Name:        req.Name,
		TokenHash:   hash,
		TokenHint:   hint,
		AllowIPs:    strings.TrimSpace(req.AllowIPs),
		Status:      model.SupplierTokenStatusActive,
		ExpiresAt:   expiresAt,
		CreatedAt:   common.GetTimestamp(),
	}
	if err := model.CreateSupplierAPIToken(token); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"token": raw, "id": token.Id})
}

func DeleteSupplierToken(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.DeleteSupplierAPIToken(c.GetInt("id"), id); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func AdminListSupplierAccounts(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	accounts, total, err := model.ListAllSupplierAccounts(limit, offset)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"items": accounts, "total": total})
}

func AdminReviewSupplierAccount(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var req supplierReviewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	updates := map[string]any{
		"reviewed_by": c.GetInt("id"),
		"reviewed_at": common.GetTimestamp(),
		"review_note": "",
		"updated_at":  common.GetTimestamp(),
	}
	switch req.Action {
	case "approve":
		updates["review_status"] = model.SupplierReviewStatusApproved
		updates["status"] = model.SupplierAccountStatusActive
	case "reject":
		updates["review_status"] = model.SupplierReviewStatusRejected
		updates["status"] = model.SupplierAccountStatusDisabled
	default:
		c.Status(http.StatusBadRequest)
		common.ApiErrorMsg(c, "action must be approve or reject")
		return
	}
	if err := model.UpdateSupplierAccountByID(id, updates); err != nil {
		if errors.Is(err, model.ErrSupplierAccountNotFound) {
			c.Status(http.StatusNotFound)
			common.ApiError(c, err)
			return
		}
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func AdminBindSupplierAccount(c *gin.Context) {
	accountID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var req supplierReviewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	if req.ChannelID <= 0 {
		c.Status(http.StatusBadRequest)
		common.ApiErrorMsg(c, "channel_id is required")
		return
	}
	account, err := model.GetSupplierAccountByID(accountID)
	if err != nil {
		c.Status(http.StatusNotFound)
		common.ApiError(c, err)
		return
	}
	if account.ReviewStatus != model.SupplierReviewStatusApproved || account.Status != model.SupplierAccountStatusActive {
		c.Status(http.StatusBadRequest)
		common.ApiErrorMsg(c, "account must be approved before binding")
		return
	}
	binding := &model.SupplierPoolAccount{
		ChannelId: req.ChannelID,
		AccountId: accountID,
		Priority:  10,
		Weight:    1,
		Enabled:   true,
		CreatedAt: common.GetTimestamp(),
	}
	if err := model.CreateSupplierPoolAccount(binding); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.UpdateSupplierAccountByID(accountID, map[string]any{"channel_id": req.ChannelID}); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

func AdminUnbindSupplierAccount(c *gin.Context) {
	accountID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.DeleteSupplierPoolAccountBindings(accountID); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.UpdateSupplierAccountByID(accountID, map[string]any{"channel_id": 0}); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
