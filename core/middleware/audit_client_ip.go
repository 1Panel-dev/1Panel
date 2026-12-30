package middleware

import (
	"sync/atomic"

	"github.com/1Panel-dev/1Panel/core/app/repo"
	"github.com/1Panel-dev/1Panel/core/utils/common"
	"github.com/gin-gonic/gin"
)

const panelProxyKey = "1panel.panel_proxy_policy"

type panelProxySnapshot struct {
	value string
	err   error
}

func AuditClientIP() gin.HandlerFunc {
	settingRepo := repo.NewISettingRepo()
	var cached atomic.Pointer[common.PanelProxyPolicy]
	load := func() (*common.PanelProxyPolicy, error) {
		setting, err := settingRepo.Get(repo.WithByKey("AllowIPTrustedProxies"))
		if err != nil {
			return nil, err
		}
		// Concurrent requests can finish out of order; only reuse an exact match.
		p := cached.Load()
		if p == nil || p.Value() != setting.Value {
			p = common.NewPanelProxyPolicy(setting.Value)
			cached.Store(p)
		}
		return p, nil
	}
	_, _ = load()
	return func(c *gin.Context) {
		p, err := load()
		if err != nil {
			p = common.NewPanelProxyPolicy("")
		}
		c.Set(panelProxyKey, panelProxySnapshot{value: p.Value(), err: err})
		c.Set(common.AuditClientIPContextKey, p.ClientIP(c))
		c.Next()
	}
}
