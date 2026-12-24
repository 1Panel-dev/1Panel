package req_helper

import (
	"crypto/tls"
	"errors"
	"net/http"
	"time"
)

// RequestOption configures one outgoing request, including each redirect hop.
type RequestOption func(*http.Request)

type requestOptionTransport struct {
	*http.Transport
	options []RequestOption
}

func (t requestOptionTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Apply headers to this hop only. net/http copies the original headers on redirects.
	req = req.Clone(req.Context())
	for _, option := range t.options {
		option(req)
	}
	return t.Transport.RoundTrip(req)
}

func newExternalHTTPClient(transport *http.Transport, timeout time.Duration, options ...RequestOption) *http.Client {
	if transport == nil {
		transport = http.DefaultTransport.(*http.Transport)
	}
	verified := transport.Clone()
	if verified.TLSClientConfig == nil {
		verified.TLSClientConfig = &tls.Config{}
	} else {
		verified.TLSClientConfig = verified.TLSClientConfig.Clone()
	}
	if verified.Proxy != nil && verified.Protocols == nil && !verified.ForceAttemptHTTP2 {
		verified.TLSClientConfig.NextProtos = []string{"http/1.1"}
	}
	verified.TLSClientConfig.InsecureSkipVerify = false
	verified.TLSClientConfig.ServerName = ""
	verified.DialTLS = nil
	verified.DialTLSContext = nil
	client := &http.Client{
		Timeout:       timeout,
		Transport:     verified,
		CheckRedirect: checkExternalRedirect,
	}
	if len(options) > 0 {
		client.Transport = requestOptionTransport{Transport: verified, options: options}
	}
	return client
}

func checkExternalRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if len(via) > 0 && via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New("refusing HTTPS redirect to an insecure scheme")
	}
	return nil
}
