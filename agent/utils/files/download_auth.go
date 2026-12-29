package files

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/buserr"
)

type DownloadAuth struct {
	AuthType string `json:"authType,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Token    string `json:"token,omitempty"`
}

func (a DownloadAuth) configure(client *http.Client, origin *url.URL) error {
	if a.AuthType == "" {
		return nil
	}
	if origin.User != nil {
		return buserr.New("ErrInvalidParams")
	}
	switch a.AuthType {
	case "basic":
		if strings.TrimSpace(a.Username) == "" || strings.Contains(a.Username, ":") || a.Password == "" {
			return buserr.New("ErrInvalidParams")
		}
	case "bearer":
		a.Token = strings.TrimSpace(a.Token)
		if a.Token == "" || strings.IndexFunc(a.Token, func(r rune) bool { return r < '!' || r > '~' }) >= 0 {
			return buserr.New("ErrInvalidParams")
		}
	default:
		return buserr.New("ErrInvalidParams")
	}
	client.Transport = &downloadAuthTransport{
		Transport: client.Transport.(*http.Transport),
		scheme:    origin.Scheme,
		host:      origin.Host,
		auth:      a,
	}
	return nil
}

type downloadAuthTransport struct {
	*http.Transport
	scheme, host string
	auth         DownloadAuth
}

func (t *downloadAuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme == t.scheme && strings.EqualFold(req.URL.Host, t.host) {
		req = req.Clone(req.Context())
		if t.auth.AuthType == "basic" {
			req.SetBasicAuth(t.auth.Username, t.auth.Password)
		} else {
			req.Header.Set("Authorization", "Bearer "+t.auth.Token)
		}
	}
	return t.Transport.RoundTrip(req)
}
