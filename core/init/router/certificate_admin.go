package router

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/1Panel-dev/1Panel/core/constant"
	"github.com/1Panel-dev/1Panel/core/global"
	"github.com/1Panel-dev/1Panel/core/utils/common"
	"github.com/gin-gonic/gin"
)

const certificateAdminHeader = "X-1Panel-Certificate-Admin"

func certificateProxyPolicy() agentProxyPolicy {
	return agentProxyPolicy{
		clear: func(req *http.Request) { req.Header.Del(certificateAdminHeader) },
		grant: func(c *gin.Context, local bool) {
			if !global.CONF.Base.IsEnterprise {
				return
			}
			path := c.Request.URL.Path
			if path != "/api/v2/websites/ssl" && !strings.HasPrefix(path, "/api/v2/websites/ssl/") && !strings.HasPrefix(path, "/api/v2/websites/ca/") {
				return
			}

			// RBAC ran before the proxy resolved the final destination. Never transfer
			// a node administrator's grant to a different node.
			node, err := common.RequestTargetNode(c)
			if node == "" {
				node = "local"
			}
			allowed := err == nil && local == (node == "local") && c.GetString(constant.CertificateAdminNodeKey) == node
			c.Request.Header.Set(certificateAdminHeader, strconv.FormatBool(allowed))
		},
	}
}
