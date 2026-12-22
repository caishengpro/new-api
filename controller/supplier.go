package controller

import (
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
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

type supplierOnboardRequest struct {
	Vendor           string   `json:"vendor"`
	CredentialType   string   `json:"credential_type"`
	Name             string   `json:"name"`
	APIKey           string   `json:"api_key"`
	RefreshToken     string   `json:"refresh_token"`
	SessionKey       string   `json:"session_key"`
	Email            string   `json:"email"`
	ProxyURL         string   `json:"proxy_url"`
	Group            string   `json:"group"`
	Models           []string `json:"models"`
	SubscriptionTier string   `json:"subscription_tier"`
}

type supplierOAuthStartRequest struct {
	ProxyURL string   `json:"proxy_url"`
	Name     string   `json:"name"`
	Group    string   `json:"group"`
	Models   []string `json:"models"`
}

type supplierOAuthCompleteRequest struct {
	State    string   `json:"state"`
	Callback string   `json:"callback"`
	Code     string   `json:"code"`
	ProxyURL string   `json:"proxy_url"`
	Name     string   `json:"name"`
	Group    string   `json:"group"`
	Models   []string `json:"models"`
}

type supplierUpdateAccountRequest struct {
	Name             string   `json:"name"`
	ProxyURL         string   `json:"proxy_url"`
	Group            string   `json:"group"`
	Models           []string `json:"models"`
	SubscriptionTier string   `json:"subscription_tier"`
}

type supplierCreateTokenRequest struct {
	Name     string `json:"name"`
	AllowIPs string `json:"allow_ips"`
	Days     int    `json:"days"`
}

type supplierReviewRequest struct {
	Action    string `json:"action"`
	ChannelID int    `json:"channel_id"`
	Note      string `json:"note"`
}

func GetSupplierConfig(c *gin.Context) {
	common.ApiSuccess(c, gin.H{
		"vendors":          []string{"openai", "anthropic", "gemini", "openrouter", "bedrock", "azure"},
		"methods":          []string{"api_key", "oauth", "session", "json_import", "file_import", "bundle_import"},
		"credential_types": []string{model.SupplierCredentialTypeAPIKey, model.SupplierCredentialTypeOAuth, model.SupplierCredentialTypeSession},
		"import_format":    "plain API keys, JSON array, or supplier JSON envelope",
	})
}

func GetSupplierStats(c *gin.Context) {
	accounts, _, err := model.ListSupplierAccounts(c.GetInt("id"), 10000, 0)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	now := common.GetTimestamp()
	startOfToday := time.Now().Truncate(24 * time.Hour).Unix()
	userID := c.GetInt("id")
	vendor := strings.ToLower(strings.TrimSpace(c.Query("vendor")))
	var channelIDs []int
	if vendor != "" {
		filtered := accounts[:0]
		for _, account := range accounts {
			if strings.EqualFold(account.Vendor, vendor) {
				filtered = append(filtered, account)
				if account.ChannelId > 0 {
					channelIDs = append(channelIDs, account.ChannelId)
				}
			}
		}
		accounts = filtered
		channelIDs = slices.Compact(slices.Sorted(slices.Values(channelIDs)))
	}
	var rangeStart int64
	switch c.Query("range") {
	case "1h":
		rangeStart = now - 60*60
	case "6h":
		rangeStart = now - 6*60*60
	case "24h":
		rangeStart = now - 24*60*60
	case "7d":
		rangeStart = now - 7*24*60*60
	case "30d":
		rangeStart = now - 30*24*60*60
	default:
		rangeStart = now - 60*60
	}

	cooldown := 0
	abnormal := 0
	for _, account := range accounts {
		if account.Status == model.SupplierAccountStatusCooldown || account.CooldownUntil > now {
			cooldown++
		}
		if account.Status == model.SupplierAccountStatusInvalid || account.LastError != "" {
			abnormal++
		}
	}

	quotaToday, err := model.SumUserQuotaInRange(userID, rangeStart, now, channelIDs)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	quotaYesterday, err := model.SumUserQuotaInRange(userID, startOfToday-24*60*60, startOfToday-1, channelIDs)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	realtime, err := model.SumUserUsedQuotaInChannels(userID, now-60, now, channelIDs)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	tokens, err := model.SumUserQuotaTokensInRange(userID, rangeStart, now, channelIDs)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	common.ApiSuccess(c, gin.H{
		"vendor":            vendor,
		"range":             c.Query("range"),
		"total_accounts":    len(accounts),
		"cooldown_accounts": cooldown,
		"abnormal_accounts": abnormal,
		"tokens":            tokens,
		"quota":             quotaToday,
		"rpm":               realtime.Rpm,
		"tpm":               realtime.Tpm,
		"quota_today":       quotaToday,
		"quota_yesterday":   quotaYesterday,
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
	vendor := strings.ToLower(strings.TrimSpace(c.Query("vendor")))
	filtered := make([]model.SupplierAccount, 0, len(accounts))
	for _, account := range accounts {
		if vendor == "" || strings.EqualFold(account.Vendor, vendor) {
			filtered = append(filtered, account.Public())
		}
	}
	if vendor != "" {
		filtered = filtered[:0]
		total = 0
		for _, account := range accounts {
			if strings.EqualFold(account.Vendor, vendor) {
				filtered = append(filtered, account.Public())
			}
		}
		total = int64(len(filtered))
	}
	common.ApiSuccess(c, gin.H{"items": filtered, "total": total})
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
	_, success, failed := createSupplierAccountsFromImport(c, input)
	common.ApiSuccess(c, gin.H{
		"success_count": success,
		"failed_count":  failed,
	})
}

func createSupplierAccountsFromImport(c *gin.Context, input service.SupplierImportInput) ([]service.SupplierImportItemResult, int, int) {
	vendor := strings.ToLower(strings.TrimSpace(input.Vendor))
	if vendor == "" {
		vendor = "openai"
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
	if resultJSON, err := common.Marshal(results); err == nil {
		batch.ResultJSON = string(resultJSON)
		_ = model.CreateSupplierBatch(batch)
	}
	return results, batch.Success, batch.Failed
}

func isDuplicateSupplierAccount(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique") || strings.Contains(message, "duplicate")
}

func CreateSupplierAccount(c *gin.Context) {
	var req supplierOnboardRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	vendor := strings.ToLower(strings.TrimSpace(req.Vendor))
	if vendor == "" {
		vendor = "openai"
	}
	credentialType := strings.ToLower(strings.TrimSpace(req.CredentialType))
	if credentialType == "" {
		credentialType = model.SupplierCredentialTypeAPIKey
	}
	if credentialType != model.SupplierCredentialTypeAPIKey &&
		credentialType != model.SupplierCredentialTypeOAuth &&
		credentialType != model.SupplierCredentialTypeSession {
		c.Status(http.StatusBadRequest)
		common.ApiErrorMsg(c, "unsupported credential type")
		return
	}
	credential := ""
	switch credentialType {
	case model.SupplierCredentialTypeAPIKey:
		credential = service.NormalizeSupplierAPIKey(req.APIKey)
	case model.SupplierCredentialTypeOAuth:
		credential = strings.TrimSpace(req.RefreshToken)
	case model.SupplierCredentialTypeSession:
		credential = strings.TrimSpace(req.SessionKey)
	}
	if credential == "" {
		c.Status(http.StatusBadRequest)
		common.ApiErrorMsg(c, "credential is required")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = strings.TrimSpace(req.Email)
	}
	if name == "" {
		name = "supplier-" + vendor
	}
	proxyCipher, err := model.EncryptSupplierSecret(strings.TrimSpace(req.ProxyURL))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	credentialCipher, err := model.EncryptSupplierSecret(credential)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	identity := service.SupplierAccountIdentity(vendor+":"+credentialType, credential)
	if strings.TrimSpace(req.Email) != "" {
		identity = service.SupplierAccountIdentity(vendor+":"+credentialType, strings.ToLower(strings.TrimSpace(req.Email)))
	}
	group := strings.TrimSpace(req.Group)
	if group == "" {
		group = "default"
	}
	account := &model.SupplierAccount{
		OwnerUserId:      c.GetInt("id"),
		CredentialType:   credentialType,
		Vendor:           vendor,
		Name:             name,
		IdentityKey:      identity,
		SubscriptionTier: strings.TrimSpace(req.SubscriptionTier),
		Status:           model.SupplierAccountStatusPending,
		ReviewStatus:     model.SupplierReviewStatusPending,
		Models:           strings.Join(req.Models, ","),
		Group:            group,
		ProxyURL:         proxyCipher,
		CredentialCipher: credentialCipher,
		CreatedAt:        common.GetTimestamp(),
		UpdatedAt:        common.GetTimestamp(),
	}
	if err := model.CreateSupplierAccount(account); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, account.Public())
}

func UpdateSupplierAccount(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var req supplierUpdateAccountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	updates := map[string]any{"updated_at": common.GetTimestamp()}
	if value := strings.TrimSpace(req.Name); value != "" {
		updates["name"] = value
	}
	if _, present := c.Request.URL.Query()["proxy_url"]; present || strings.TrimSpace(req.ProxyURL) != "" {
		proxyCipher, err := model.EncryptSupplierSecret(strings.TrimSpace(req.ProxyURL))
		if err != nil {
			common.ApiError(c, err)
			return
		}
		updates["proxy_url"] = proxyCipher
	}
	if value := strings.TrimSpace(req.Group); value != "" {
		updates["group"] = value
	}
	if len(req.Models) > 0 {
		updates["models"] = strings.Join(req.Models, ",")
	}
	if value := strings.TrimSpace(req.SubscriptionTier); value != "" {
		updates["subscription_tier"] = value
	}
	if err := model.UpdateSupplierAccount(c.GetInt("id"), id, updates); err != nil {
		if errors.Is(err, model.ErrSupplierAccountNotFound) {
			c.Status(http.StatusNotFound)
		}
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

func StartSupplierOAuth(c *gin.Context) {
	var req supplierOAuthStartRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	session, err := service.StartSupplierOAuth(c.GetInt("id"), req.ProxyURL, req.Name, req.Group, req.Models)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, session)
}

func CompleteSupplierOAuth(c *gin.Context) {
	var req supplierOAuthCompleteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	result, err := service.CompleteSupplierOAuthPKCE(
		c.GetInt("id"),
		strings.TrimSpace(req.State),
		strings.TrimSpace(req.Callback),
		"",
		req.ProxyURL,
		req.Name,
		req.Group,
		req.Models,
	)
	if err != nil {
		c.Status(http.StatusBadRequest)
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, result)
}

func ImportSupplierBatches(c *gin.Context) {
	var req supplierImportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	content := strings.TrimSpace(req.Content)
	if strings.HasPrefix(content, "!BUNDLE!") {
		decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(content, "!BUNDLE!")))
		if err != nil {
			c.Status(http.StatusBadRequest)
			common.ApiErrorMsg(c, "invalid account bundle")
			return
		}
		content = string(decoded)
	}
	input, err := service.ParseSupplierImportFlexible(content)
	if err != nil {
		c.Status(http.StatusBadRequest)
		common.ApiError(c, err)
		return
	}
	_, success, failed := createSupplierAccountsFromImport(c, input)
	common.ApiSuccess(c, gin.H{
		"success_count": success,
		"failed_count":  failed,
	})
}

func ListSupplierBatches(c *gin.Context) {
	batches, err := model.ListSupplierBatches(c.GetInt("id"), 50)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, batches)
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
	public := make([]model.SupplierAccount, 0, len(accounts))
	for i := range accounts {
		public = append(public, accounts[i].Public())
	}
	common.ApiSuccess(c, gin.H{"items": public, "total": total})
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
		"review_note": strings.TrimSpace(req.Note),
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
