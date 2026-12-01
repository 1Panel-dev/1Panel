package req_helper

import (
	"net/http"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/xpack"
)

// WithAppStoreUserAgent identifies the node to the official app store origins.
func WithAppStoreUserAgent(req *http.Request) {
	target := req.URL
	if target.Scheme != "https" || (target.Port() != "" && target.Port() != "443") {
		return
	}
	switch strings.ToLower(target.Hostname()) {
	case global.AppRepoHostCN, global.AppRepoHostIntl:
		original := req.UserAgent()
		if _, set := req.Header["User-Agent"]; !set {
			// net/http adds this default only when writing the store's HTTP/1.1 request.
			original = "Go-http-client/1.1"
		}
		req.Header.Set("User-Agent", strings.TrimSpace(original+" "+appStoreUserAgent()))
	}
}

func appStoreUserAgent() string {
	edition := "community"
	if global.CONF.Base.IsEnterprise {
		edition = "enterprise"
	} else if xpack.MultiNodeProvider.IsXpack() {
		edition = "pro"
	}
	version := strings.TrimPrefix(strings.TrimSpace(global.CONF.Base.Version), "v")
	if version == "" {
		version = "unknown"
	}
	return "1Panel/" + version + " (edition=" + edition + ")"
}
