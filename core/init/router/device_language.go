package router

import (
	"net/http"

	"github.com/1Panel-dev/1Panel/core/app/auth"
	"github.com/1Panel-dev/1Panel/core/utils/xpack"
	"github.com/gin-gonic/gin"
)

const languageCommandHeader = "X-Panel-Language-Command"

// A device settings grant alone must never grant a shell.
func languageProxyPolicy() agentProxyPolicy {
	return agentProxyPolicy{
		clear: func(r *http.Request) { r.Header.Del(languageCommandHeader) },
		grant: func(c *gin.Context, _ bool) {
			switch c.Request.URL.Path {
			case "/api/v2/toolbox/device/language", "/api/v2/toolbox/device/language/command":
			default:
				return
			}
			if _, err := auth.RequireAPIKeySession(c); err != nil {
				return
			}
			provider, ok := xpack.AuthProvider.(auth.APIKeyOwnerProvider)
			if !ok {
				return
			}
			if owner, err := provider.CurrentAPIKeyOwner(c); err == nil && owner.IsSuperAdmin {
				c.Request.Header.Set(languageCommandHeader, "1")
			}
		},
	}
}
