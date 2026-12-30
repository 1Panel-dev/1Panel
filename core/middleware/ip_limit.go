package middleware

import (
	"crypto/md5"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"os"
	"path"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/core/app/api/v2/helper"
	"github.com/1Panel-dev/1Panel/core/app/repo"
	"github.com/1Panel-dev/1Panel/core/global"
	"github.com/1Panel-dev/1Panel/core/utils/common"
	"github.com/1Panel-dev/1Panel/core/utils/security"
	"github.com/gin-gonic/gin"
)

type SourcePolicy struct {
	Bypass  func(*gin.Context) bool
	Resolve func(*gin.Context, string) (clientIP string, allowed bool)
}

func WhiteAllow(policies ...SourcePolicy) gin.HandlerFunc {
	policies = append([]SourcePolicy(nil), policies...)
	return func(c *gin.Context) {
		for _, policy := range policies {
			if policy.Bypass == nil {
				continue
			}
			allowed := policy.Bypass(c)
			if c.IsAborted() {
				return
			}
			if allowed {
				c.Next()
				return
			}
		}
		tokenString := c.GetHeader("X-Panel-Local-Token")
		remoteIP := common.GetRealClientIP(c)
		if isLocalSyncRequest(c.Request.URL.Path, remoteIP, tokenString) {
			c.Set("LOCAL_REQUEST", true)
			c.Next()
			return
		}

		settingRepo := repo.NewISettingRepo()
		value, _ := c.Get(panelProxyKey)
		snapshot, _ := value.(panelProxySnapshot)
		if snapshot.err != nil {
			helper.InternalServer(c, snapshot.err)
			return
		}
		clientIP := common.PanelClientIP(c)
		for _, policy := range policies {
			if policy.Resolve == nil {
				continue
			}
			resolved, allowed := policy.Resolve(c, snapshot.value)
			if c.IsAborted() {
				return
			}
			if resolved != "" {
				clientIP = resolved
			}
			if allowed {
				c.Next()
				return
			}
		}
		allowIPs, err := settingRepo.GetValueByKey("AllowIPs")
		if err != nil {
			helper.InternalServer(c, err)
			return
		}

		if security.PanelIPAllowed(allowIPs, clientIP) {
			c.Next()
			return
		}
		code := security.LoadErrCode()
		helper.ErrWithHtml(c, code, "err_ip_limit")
	}
}

func LocalReqCheck() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !c.GetBool("LOCAL_REQUEST") {
			helper.BadAuth(c, "ErrNotLogin", nil)
			return
		}
		c.Next()
	}
}

func isLocalSyncRequest(reqPath, clientIP, token string) bool {
	ip := net.ParseIP(clientIP)
	if ip == nil || !ip.IsLoopback() {
		return false
	}

	switch reqPath {
	case "/api/v2/core/xpack/sync/ssl", "/api/v2/core/xpack/sync/php/extensions", "/api/v2/core/settings/ssl/reload":
		if token == "" {
			return false
		}
		data, err := os.ReadFile(path.Join(global.CONF.Base.InstallDir, "1panel/tmp/.secret"))
		if err != nil {
			return false
		}
		secret := strings.TrimSpace(string(data))
		if secret == "" {
			return false
		}
		digest := md5.Sum([]byte(secret + "-" + time.Now().Format("2006-01-02")))
		expected := hex.EncodeToString(digest[:])[:16]
		return subtle.ConstantTimeCompare([]byte(token), []byte(expected)) == 1
	default:
		return false
	}
}
