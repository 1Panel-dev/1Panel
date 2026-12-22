package service

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"golang.org/x/net/idna"
)

func validNetworkURL(u *url.URL) bool {
	if (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		return strings.HasPrefix(u.Host, "[") == strings.Contains(host, ":")
	}
	ascii, err := idna.Lookup.ToASCII(host)
	return err == nil && !strings.HasPrefix(u.Host, "[") && validNetworkName(ascii, false)
}

// Each redirect gets its own trace. Callbacks can outlive RoundTrip or overlap
// when the dialer tries more than one address.
type networkTransport struct {
	transport *http.Transport
	hops      []dto.NetworkHop
}

func (t *networkTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	start := time.Now()
	var mu sync.Mutex
	var dnsStart, tlsStart time.Time
	connects := make(map[string]time.Time)
	hop := dto.NetworkHop{Host: request.URL.Host, Scheme: request.URL.Scheme}
	elapsed := func(from time.Time) *float64 {
		ms := float64(time.Since(from)) / float64(time.Millisecond)
		return &ms
	}
	trace := &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			mu.Lock()
			hop.RemoteIP, _, _ = net.SplitHostPort(info.Conn.RemoteAddr().String())
			mu.Unlock()
		},
		DNSStart: func(httptrace.DNSStartInfo) { mu.Lock(); dnsStart = time.Now(); mu.Unlock() },
		DNSDone: func(httptrace.DNSDoneInfo) {
			mu.Lock()
			if !dnsStart.IsZero() {
				hop.DNS = elapsed(dnsStart)
			}
			mu.Unlock()
		},
		// Dual-stack dials can overlap. Time the successful address only.
		ConnectStart: func(_, address string) {
			mu.Lock()
			connects[address] = time.Now()
			mu.Unlock()
		},
		ConnectDone: func(_, address string, err error) {
			mu.Lock()
			if from, ok := connects[address]; ok && err == nil && hop.TCP == nil {
				hop.TCP = elapsed(from)
			}
			delete(connects, address)
			mu.Unlock()
		},
		TLSHandshakeStart: func() { mu.Lock(); tlsStart = time.Now(); mu.Unlock() },
		TLSHandshakeDone: func(tls.ConnectionState, error) {
			mu.Lock()
			if !tlsStart.IsZero() {
				hop.TLS = elapsed(tlsStart)
			}
			mu.Unlock()
		},
		GotFirstResponseByte: func() { mu.Lock(); hop.TTFB = float64(time.Since(start)) / float64(time.Millisecond); mu.Unlock() },
	}
	response, err := t.transport.RoundTrip(request.WithContext(httptrace.WithClientTrace(request.Context(), trace)))
	mu.Lock()
	if response != nil {
		hop.StatusCode = response.StatusCode
	}
	t.hops = append(t.hops, hop)
	mu.Unlock()
	return response, err
}

func checkNetworkHTTP(ctx context.Context, req dto.NetworkCheck, result *dto.NetworkResult) error {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DisableCompression = true
	transport.MaxResponseHeaderBytes = 65536
	defer transport.CloseIdleConnections()
	tracker := &networkTransport{transport: transport}
	client := http.Client{Transport: tracker, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if !req.FollowRedirects {
			return http.ErrUseLastResponse
		}
		if len(via) > 5 {
			return errRedirectLimit
		}
		if len(next.URL.String()) > 2048 || !validNetworkURL(next.URL) {
			return buserr.New("ErrDiagnosticTarget")
		}
		next.Header.Del("Referer")
		return nil
	}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, req.Target, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	result.Hops = tracker.hops
	if err != nil {
		return err
	}
	defer response.Body.Close()
	result.StatusCode = response.StatusCode
	result.Protocol = response.Proto
	var out strings.Builder
	// Never forward arbitrary reason phrases, cookies, redirect URLs or private headers.
	out.WriteString(response.Proto + " " + strconv.Itoa(response.StatusCode) + " " + http.StatusText(response.StatusCode) + "\n")
	headers := make(http.Header)
	for _, key := range []string{
		"Date", "Server", "Content-Type", "Content-Length", "Content-Encoding", "Cache-Control",
		"Vary", "Last-Modified", "Accept-Ranges", "Strict-Transport-Security", "X-Content-Type-Options", "X-Frame-Options",
	} {
		if values := response.Header.Values(key); len(values) > 0 {
			headers[key] = values
		}
	}
	_ = headers.Write(&out)
	result.Output = out.String()
	return nil
}

var errRedirectLimit = errors.New("HTTP: too many redirects (5)")

// Nested transport errors can include the original URL or Location header.
func safeHTTPError(err error) string {
	if errors.Is(err, errRedirectLimit) {
		return errRedirectLimit.Error()
	}
	var op *net.OpError
	if errors.As(err, &op) {
		return "HTTP: " + op.Op + " failed"
	}
	return "HTTP request failed"
}
