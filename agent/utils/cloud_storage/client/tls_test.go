package client

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStorageHTTPTransport(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	base := http.DefaultTransport.(*http.Transport)
	baseline := base.Clone()
	originalTLS := base.TLSClientConfig
	for _, tc := range []struct {
		name     string
		vars     map[string]interface{}
		customCA bool
	}{
		{"default", nil, false},
		{"nil CA", map[string]interface{}{"caCertPEM": nil}, false},
		{"blank CA", map[string]interface{}{"caCertPEM": " \n\t"}, false},
		{"custom CA", map[string]interface{}{"caCertPEM": string(cert)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr, err := newStorageHTTPTransport(tc.vars)
			if err != nil {
				t.Fatal(err)
			}
			defer tr.CloseIdleConnections()
			if tr.Proxy != nil {
				t.Fatal("storage requests must bypass environment proxies")
			}
			if tr == base || tr.TLSClientConfig == nil || tr.TLSClientConfig == originalTLS {
				t.Fatal("expected private transport and TLS configuration")
			}
			if tr.IdleConnTimeout <= 0 || tr.IdleConnTimeout != baseline.IdleConnTimeout ||
				tr.TLSHandshakeTimeout <= 0 || tr.TLSHandshakeTimeout != baseline.TLSHandshakeTimeout || tr.DialContext == nil {
				t.Fatalf("unexpected transport: idle=%v handshake=%v dialer=%t",
					tr.IdleConnTimeout, tr.TLSHandshakeTimeout, tr.DialContext != nil)
			}
			if tr.TLSClientConfig.InsecureSkipVerify || (tr.TLSClientConfig.RootCAs != nil) != tc.customCA {
				t.Fatal("unexpected certificate verification settings")
			}
			if tc.customCA {
				client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
				resp, err := client.Get(srv.URL)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
			}
			if http.DefaultTransport != base || base.Proxy == nil || base.TLSClientConfig != originalTLS ||
				base.IdleConnTimeout != baseline.IdleConnTimeout || base.TLSHandshakeTimeout != baseline.TLSHandshakeTimeout {
				t.Fatal("modified default transport")
			}
		})
	}
	if _, err := newStorageHTTPTransport(map[string]interface{}{"caCertPEM": "invalid"}); err == nil {
		t.Fatal("expected invalid CA to be rejected")
	}
}

func TestStorageHTTPTransportFallback(t *testing.T) {
	base := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = base })
	http.DefaultTransport = struct{ http.RoundTripper }{base}
	tr, err := newStorageHTTPTransport(nil)
	if err != nil {
		t.Fatal(err)
	}
	if tr.Proxy != nil || tr.DialContext == nil || tr.IdleConnTimeout <= 0 || tr.TLSHandshakeTimeout <= 0 {
		t.Fatal("fallback must connect directly with dial, idle and handshake timeouts")
	}
}
