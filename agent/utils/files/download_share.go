package files

import (
	"net/url"
	"regexp"
	"strings"
)

const shareDownloadPath = "/api/v2/files/share/download"

var shareDownloadCode = regexp.MustCompile(`^[A-Za-z0-9]{10,16}$`)

func prepareShareDownload(u *url.URL, password string) bool {
	query := u.Query()
	var code string
	if u.Path == shareDownloadPath {
		code = query.Get("code")
		if password == "" {
			password = query.Get("password")
		}
	} else if pageCode, ok := strings.CutPrefix(u.Path, "/s/"); ok {
		code = strings.TrimSuffix(pageCode, "/")
	}
	if !shareDownloadCode.MatchString(code) {
		return false
	}
	if password == "" {
		fragment, _ := url.ParseQuery(u.EscapedFragment())
		password = fragment.Get("k")
	}
	node := query.Get("operateNode")
	if node == "" {
		node = "local"
	}
	query = url.Values{"code": {code}, "operateNode": {node}}
	if password != "" {
		query.Set("password", strings.TrimSpace(password))
	}
	u.Path, u.RawPath = shareDownloadPath, ""
	u.RawQuery, u.Fragment, u.RawFragment = query.Encode(), "", ""
	return true
}
