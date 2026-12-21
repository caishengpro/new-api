package service

import (
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

type SupplierImportAccount struct {
	Name     string   `json:"name"`
	APIKey   string   `json:"api_key"`
	Email    string   `json:"email"`
	ProxyURL string   `json:"proxy_url"`
	Group    string   `json:"group"`
	Models   []string `json:"models"`
	Remark   string   `json:"remark"`
}

type SupplierImportDefaults struct {
	Vendor   string   `json:"vendor"`
	Group    string   `json:"group"`
	ProxyURL string   `json:"proxy_url"`
	Models   []string `json:"models"`
	Remark   string   `json:"remark"`
}

type SupplierImportInput struct {
	Version  int                     `json:"version"`
	Vendor   string                  `json:"vendor"`
	Default  SupplierImportDefaults  `json:"default"`
	Accounts []SupplierImportAccount `json:"accounts"`
}

type SupplierImportItemResult struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

var errSupplierInvalidImport = errors.New("invalid supplier import")

func ParseSupplierImport(text string) (SupplierImportInput, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return SupplierImportInput{}, fmt.Errorf("%w: empty input", errSupplierInvalidImport)
	}
	if strings.HasPrefix(text, "[") || strings.HasPrefix(text, "{") {
		var input SupplierImportInput
		if err := common.Unmarshal([]byte(text), &input); err != nil {
			return SupplierImportInput{}, fmt.Errorf("%w: %v", errSupplierInvalidImport, err)
		}
		if len(input.Accounts) == 0 {
			return SupplierImportInput{}, fmt.Errorf("%w: no accounts", errSupplierInvalidImport)
		}
		if input.Vendor == "" {
			input.Vendor = input.Default.Vendor
		}
		return input, nil
	}
	input := SupplierImportInput{Version: 1}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, proxy := parseSupplierKeyLine(line)
		input.Accounts = append(input.Accounts, SupplierImportAccount{APIKey: key, ProxyURL: proxy})
	}
	if len(input.Accounts) == 0 {
		return SupplierImportInput{}, fmt.Errorf("%w: no keys", errSupplierInvalidImport)
	}
	return input, nil
}

func parseSupplierKeyLine(line string) (string, string) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "", ""
	}
	key := fields[0]
	proxy := ""
	if len(fields) > 1 && strings.Contains(fields[1], "://") {
		proxy = fields[1]
	}
	return key, proxy
}

func NormalizeSupplierAPIKey(key string) string {
	key = strings.TrimSpace(key)
	if idx := strings.Index(key, "sk-"); idx > 0 {
		return strings.TrimSpace(key[idx:])
	}
	return key
}

func SupplierAccountIdentity(vendor, key string) string {
	return model.HashSupplierToken(vendor + ":" + key)
}
