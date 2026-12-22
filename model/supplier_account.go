package model

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const (
	SupplierAccountStatusPending  = "pending"
	SupplierAccountStatusActive   = "active"
	SupplierAccountStatusCooldown = "cooldown"
	SupplierAccountStatusInvalid  = "invalid"
	SupplierAccountStatusDisabled = "disabled"

	SupplierCredentialTypeAPIKey  = "api_key"
	SupplierCredentialTypeOAuth   = "oauth"
	SupplierCredentialTypeSession = "session"

	SupplierReviewStatusPending  = "pending"
	SupplierReviewStatusApproved = "approved"
	SupplierReviewStatusRejected = "rejected"

	SupplierTokenStatusActive  = "active"
	SupplierTokenStatusRevoked = "revoked"
)

var ErrSupplierAccountNotFound = errors.New("supplier account not found")
var ErrSupplierTokenNotFound = errors.New("supplier api token not found")

type SupplierAccount struct {
	Id                  int    `json:"id"`
	OwnerUserId         int    `json:"owner_user_id" gorm:"index;not null"`
	CredentialType      string `json:"credential_type" gorm:"type:varchar(32);not null"`
	Vendor              string `json:"vendor" gorm:"type:varchar(64);not null"`
	Name                string `json:"name" gorm:"type:varchar(128)"`
	IdentityKey         string `json:"identity_key" gorm:"type:varchar(255);uniqueIndex;not null"`
	SubscriptionTier    string `json:"subscription_tier" gorm:"type:varchar(32)"`
	Status              string `json:"status" gorm:"type:varchar(32);not null;index"`
	ReviewStatus        string `json:"review_status" gorm:"type:varchar(32);not null;index"`
	ReviewedBy          int    `json:"reviewed_by"`
	ReviewedAt          int64  `json:"reviewed_at" gorm:"bigint"`
	ReviewNote          string `json:"review_note" gorm:"type:varchar(512)"`
	ChannelId           int    `json:"channel_id" gorm:"index"`
	CooldownUntil       int64  `json:"cooldown_until" gorm:"bigint;index"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	Models              string `json:"models" gorm:"type:text"`
	Group               string `json:"group" gorm:"type:varchar(64);default:'default'"`
	ProxyURL            string `json:"-" gorm:"type:text"`
	ProxyConfigured     bool   `json:"proxy_configured" gorm:"-"`
	CredentialCipher    string `json:"-" gorm:"type:text;not null"`
	LastError           string `json:"last_error" gorm:"type:varchar(512)"`
	LastCheckedAt       int64  `json:"last_checked_at" gorm:"bigint"`
	BatchId             int    `json:"batch_id" gorm:"index"`
	CreatedAt           int64  `json:"created_at" gorm:"bigint;index"`
	UpdatedAt           int64  `json:"updated_at" gorm:"bigint"`
}

func (SupplierAccount) TableName() string {
	return "supplier_accounts"
}

type SupplierPoolAccount struct {
	Id            int   `json:"id"`
	ChannelId     int   `json:"channel_id" gorm:"index;not null;uniqueIndex:idx_supplier_pool_channel_account"`
	AccountId     int   `json:"account_id" gorm:"index;not null;uniqueIndex:idx_supplier_pool_channel_account"`
	Priority      int   `json:"priority"`
	Weight        int   `json:"weight"`
	Enabled       bool  `json:"enabled"`
	CooldownUntil int64 `json:"cooldown_until" gorm:"bigint;index"`
	CreatedAt     int64 `json:"created_at" gorm:"bigint;index"`
}

func (SupplierPoolAccount) TableName() string {
	return "supplier_pool_accounts"
}

func (a *SupplierAccount) Public() SupplierAccount {
	copy := *a
	hasProxy := copy.ProxyURL != ""
	copy.CredentialCipher = ""
	copy.ProxyURL = ""
	if hasProxy {
		copy.ProxyConfigured = true
	}
	return copy
}

type SupplierBatch struct {
	Id          int    `json:"id"`
	OwnerUserId int    `json:"owner_user_id" gorm:"index;not null"`
	SourceType  string `json:"source_type" gorm:"type:varchar(32);not null"`
	Vendor      string `json:"vendor" gorm:"type:varchar(64)"`
	Total       int    `json:"total"`
	Success     int    `json:"success"`
	Failed      int    `json:"failed"`
	ResultJSON  string `json:"result_json" gorm:"type:text"`
	CreatedAt   int64  `json:"created_at" gorm:"bigint;index"`
}

func (SupplierBatch) TableName() string {
	return "supplier_batches"
}

type SupplierAPIToken struct {
	Id          int    `json:"id"`
	OwnerUserId int    `json:"owner_user_id" gorm:"index;not null"`
	Name        string `json:"name" gorm:"type:varchar(64);not null"`
	TokenHash   string `json:"-" gorm:"type:varchar(64);uniqueIndex;not null"`
	TokenHint   string `json:"token_hint" gorm:"type:varchar(16)"`
	AllowIPs    string `json:"allow_ips" gorm:"type:text"`
	Scopes      string `json:"-" gorm:"type:text"`
	Status      string `json:"status" gorm:"type:varchar(32);index"`
	ExpiresAt   int64  `json:"expires_at" gorm:"bigint;index"`
	LastUsedAt  int64  `json:"last_used_at" gorm:"bigint"`
	CreatedAt   int64  `json:"created_at" gorm:"bigint"`
}

func (SupplierAPIToken) TableName() string {
	return "supplier_api_tokens"
}

func supplierEncryptionKey() []byte {
	sum := sha256.Sum256([]byte("new-api/supplier-credentials/v1:" + common.SessionSecret))
	return sum[:]
}

// EncryptSupplierSecret returns a versioned AES-GCM ciphertext. The version
// prefix allows rotating the derivation key without rewriting old records.
func EncryptSupplierSecret(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	block, err := aes.NewCipher(supplierEncryptionKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return "v1:" + base64.RawStdEncoding.EncodeToString(sealed), nil
}

func DecryptSupplierSecret(ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	version, payload, ok := strings.Cut(ciphertext, ":")
	if !ok || version != "v1" {
		return "", fmt.Errorf("unsupported supplier credential version")
	}
	data, err := base64.RawStdEncoding.DecodeString(payload)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(supplierEncryptionKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", fmt.Errorf("invalid supplier credential ciphertext")
	}
	nonce, encrypted := data[:gcm.NonceSize()], data[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, encrypted, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func HashSupplierToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func NewSupplierToken() (string, string, string) {
	secretBytes := make([]byte, 32)
	if _, err := rand.Read(secretBytes); err != nil {
		return "", "", ""
	}
	raw := "sok_" + base64.RawURLEncoding.EncodeToString(secretBytes)
	hint := raw[:4] + "..." + raw[len(raw)-4:]
	return raw, HashSupplierToken(raw), hint
}

func SupplierTokenMatches(raw, hash string) bool {
	sum := sha256.Sum256([]byte(raw))
	actual := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(actual), []byte(hash)) == 1
}

func CreateSupplierAccount(account *SupplierAccount) error {
	return DB.Create(account).Error
}

func GetSupplierAccount(ownerUserID, id int) (*SupplierAccount, error) {
	var account SupplierAccount
	err := DB.Where("id = ? AND owner_user_id = ?", id, ownerUserID).First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSupplierAccountNotFound
	}
	if err != nil {
		return nil, err
	}
	return &account, nil
}

func GetSupplierAccountByID(id int) (*SupplierAccount, error) {
	var account SupplierAccount
	err := DB.Where("id = ?", id).First(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrSupplierAccountNotFound
	}
	if err != nil {
		return nil, err
	}
	return &account, nil
}

func ListSupplierAccounts(ownerUserID int, limit, offset int) ([]SupplierAccount, int64, error) {
	if ownerUserID < 0 {
		ownerUserID = 0
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var accounts []SupplierAccount
	var total int64
	query := DB.Model(&SupplierAccount{})
	if ownerUserID > 0 {
		query = query.Where("owner_user_id = ?", ownerUserID)
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := query.Order("id DESC").Limit(limit).Offset(offset).Find(&accounts).Error; err != nil {
		return nil, 0, err
	}
	return accounts, total, nil
}

func UpdateSupplierAccount(ownerUserID, id int, updates map[string]any) error {
	if len(updates) == 0 {
		return nil
	}
	result := DB.Model(&SupplierAccount{}).Where("id = ? AND owner_user_id = ?", id, ownerUserID).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrSupplierAccountNotFound
	}
	return nil
}

func DeleteSupplierAccount(ownerUserID, id int) error {
	result := DB.Where("id = ? AND owner_user_id = ?", id, ownerUserID).Delete(&SupplierAccount{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrSupplierAccountNotFound
	}
	return nil
}

func CreateSupplierBatch(batch *SupplierBatch) error {
	return DB.Create(batch).Error
}

func ListSupplierBatches(ownerUserID int, limit int) ([]SupplierBatch, error) {
	batches := make([]SupplierBatch, 0)
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	err := DB.Where("owner_user_id = ?", ownerUserID).Order("id DESC").Limit(limit).Find(&batches).Error
	return batches, err
}

func CreateSupplierAPIToken(token *SupplierAPIToken) error {
	return DB.Create(token).Error
}

func FindSupplierAPITokenByHash(hash string) (*SupplierAPIToken, error) {
	var token SupplierAPIToken
	err := DB.Where("token_hash = ?", hash).First(&token).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &token, nil
}

func ListSupplierAPITokens(ownerUserID int) ([]SupplierAPIToken, error) {
	tokens := make([]SupplierAPIToken, 0)
	err := DB.Where("owner_user_id = ?", ownerUserID).Order("id DESC").Find(&tokens).Error
	return tokens, err
}

func DeleteSupplierAPIToken(ownerUserID, id int) error {
	result := DB.Where("id = ? AND owner_user_id = ?", id, ownerUserID).Delete(&SupplierAPIToken{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrSupplierTokenNotFound
	}
	return nil
}

func ClearSupplierPoolAccountCooldown(accountID int) error {
	return DB.Model(&SupplierPoolAccount{}).Where("account_id = ?", accountID).Updates(map[string]any{"cooldown_until": 0}).Error
}

func UpdateSupplierPoolAccountCooldown(accountID int, updates map[string]any) error {
	poolUpdates := make(map[string]any, 2)
	if cooldown, ok := updates["cooldown_until"]; ok {
		poolUpdates["cooldown_until"] = cooldown
	}
	if status, ok := updates["status"].(string); ok && status == SupplierAccountStatusInvalid {
		poolUpdates["enabled"] = false
	}
	if len(poolUpdates) == 0 {
		return nil
	}
	return DB.Model(&SupplierPoolAccount{}).Where("account_id = ?", accountID).Updates(poolUpdates).Error
}

func CreateSupplierPoolAccount(binding *SupplierPoolAccount) error {
	return DB.Create(binding).Error
}

func DeleteSupplierPoolAccountBindings(accountID int) error {
	return DB.Where("account_id = ?", accountID).Delete(&SupplierPoolAccount{}).Error
}

func ListSupplierPoolAccounts(channelID int) ([]SupplierPoolAccount, error) {
	bindings := make([]SupplierPoolAccount, 0)
	err := DB.Where("channel_id = ?", channelID).Order("priority DESC, id ASC").Find(&bindings).Error
	return bindings, err
}

func TouchSupplierAPIToken(id int, now int64) error {
	return DB.Model(&SupplierAPIToken{}).Where("id = ?", id).Update("last_used_at", now).Error
}

func ListAllSupplierAccounts(limit, offset int) ([]SupplierAccount, int64, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var accounts []SupplierAccount
	var total int64
	if err := DB.Model(&SupplierAccount{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := DB.Order("id DESC").Limit(limit).Offset(offset).Find(&accounts).Error; err != nil {
		return nil, 0, err
	}
	return accounts, total, nil
}

func UpdateSupplierAccountByID(id int, updates map[string]any) error {
	if len(updates) == 0 {
		return nil
	}
	result := DB.Model(&SupplierAccount{}).Where("id = ?", id).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrSupplierAccountNotFound
	}
	return nil
}

func DeleteSupplierAccountByID(id int) error {
	result := DB.Where("id = ?", id).Delete(&SupplierAccount{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrSupplierAccountNotFound
	}
	return nil
}
