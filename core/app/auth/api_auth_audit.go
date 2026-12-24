package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/1Panel-dev/1Panel/core/buserr"
	"github.com/1Panel-dev/1Panel/core/utils/apikey_audit"
	"github.com/1Panel-dev/1Panel/core/utils/common"
	"github.com/gin-gonic/gin"
)

var apiAccessAudit = apikey_audit.RecordAccess

func apiAuthAuditReason(err error) string {
	var business buserr.BusinessError
	if errors.As(err, &business) {
		switch business.Msg {
		case "ErrApiConfigKeyInvalid":
			return apikey_audit.AccessInvalidCredential
		case "ErrApiConfigKeyExpired":
			return apikey_audit.AccessCredentialExpired
		case "ErrApiConfigStatusInvalid":
			return apikey_audit.AccessUnavailable
		case "ErrApiConfigKeyTimeInvalid":
			return apikey_audit.AccessTimestampInvalid
		case "ErrApiConfigIPInvalid":
			return apikey_audit.AccessIPNotAllowed
		}
	}
	return apikey_audit.AccessConfigUnavailable
}

func recordAPIAuthFailure(c *gin.Context, config APIAuthConfig, reason string, signatureVerified bool) {
	clientIP := common.AuditClientIP(c)
	if signatureVerified {
		clientIP = GetAPIClientIP(c, config.ApiTrustedProxies)
	}
	recordAPIAccess(apikey_audit.AccessEvent{Reason: reason, ClientIP: clientIP})
}

func recordAPIAuthSuccess(c *gin.Context, config APIAuthConfig) {
	event := apikey_audit.AccessEvent{
		Authenticated: true, ClientIP: c.GetString("API_AUTH_CLIENT_IP"),
		KeyID: config.KeyID, KeyName: config.KeyName, User: c.GetString("API_AUTH_USERNAME"),
	}
	if config.KeyID != "" {
		event.Identity = "key:" + config.KeyID
	} else {
		fingerprint := sha256.Sum256([]byte(config.ApiKey))
		event.Identity = "legacy:" + hex.EncodeToString(fingerprint[:])
		event.KeyName = "Legacy API Key"
		ownerType, ownerID := c.GetString("API_AUTH_OWNER_TYPE"), c.GetString("API_AUTH_OWNER_ID")
		if (ownerType == APIKeyOwnerPanelAdmin || ownerType == APIKeyOwnerEnterpriseUser) && ownerID != "" {
			event.KeyID = "legacy:" + ownerType + ":" + ownerID
		}
	}
	recordAPIAccess(event)
}

func recordAPIAccess(event apikey_audit.AccessEvent) {
	defer func() { _ = recover() }()
	apiAccessAudit(event)
}
