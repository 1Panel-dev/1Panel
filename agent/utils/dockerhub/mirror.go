package dockerhub

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var ErrMirrorUnreachable = errors.New("cannot connect to registry mirror")
var ErrMirrorRateLimited = errors.New("registry mirror rate limit exceeded (HTTP 429)")

type registryStatusError struct {
	host       string
	status     int
	challenges []string
}

func (e *registryStatusError) Error() string { return fmt.Sprintf("%s: HTTP %d", e.host, e.status) }

func ResolveMirror(ctx context.Context, mirror, repository, tag string, platform Platform) (Target, bool, error) {
	base, err := url.Parse(strings.TrimRight(mirror, "/"))
	if err != nil || !validRegistryURL(base) || base.RawQuery != "" {
		return Target{}, false, errors.New("invalid Docker registry mirror URL")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	httpClient := *mirrorHTTPClient
	if base.Scheme == "https" {
		transport, err := mirrorTLSTransport(filepath.Join("/etc/docker/certs.d", base.Host))
		if err != nil {
			return Target{}, false, err
		}
		if transport != nil {
			defer transport.CloseIdleConnections()
			httpClient.Transport = hostMirrorTransport{host: base.Host, transport: transport}
		}
	}
	client := Client{HTTP: &httpClient, repository: repository, mirror: base.String()}
	target, compatible, err := client.Resolve(ctx, tag, platform)
	var challenge *registryStatusError
	if !errors.As(err, &challenge) || challenge.status != http.StatusUnauthorized || challenge.host != base.Host {
		return target, compatible, err
	}
	tokenURL := challenge.tokenURL(base, repository)
	if tokenURL == nil {
		return Target{}, false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tokenURL.String(), nil)
	if err != nil {
		return Target{}, false, err
	}
	if err := client.loadToken(req); err != nil {
		return Target{}, false, err
	}
	return client.Resolve(ctx, tag, platform)
}

func validRegistryURL(u *url.URL) bool {
	return u != nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.Hostname() != "." && u.Hostname() != ".." && u.User == nil && u.Fragment == ""
}

var authParams = regexp.MustCompile(`(?:^|,)\s*(?:([a-zA-Z]+)\s+)?([a-zA-Z]+)\s*=\s*(?:"([^"]*)"|([^,\s]+))`)

func (e *registryStatusError) tokenURL(mirror *url.URL, repository string) *url.URL {
	for _, header := range e.challenges {
		bearer := false
		params := make(map[string]string)
		for _, field := range authParams.FindAllStringSubmatch(header, -1) {
			if field[1] != "" {
				bearer = strings.EqualFold(field[1], "Bearer")
			}
			if bearer {
				params[strings.ToLower(field[2])] = field[3] + field[4]
			}
		}
		realm, err := url.Parse(params["realm"])
		if err != nil || !validRegistryURL(realm) || (mirror.Scheme == "https" && realm.Scheme != "https") {
			continue
		}
		query := realm.Query()
		if service := params["service"]; service != "" {
			query.Set("service", service)
		}
		scope := params["scope"]
		if scope == "" {
			scope = "repository:" + repository + ":pull"
		}
		query.Set("scope", scope)
		realm.RawQuery = query.Encode()
		return realm
	}
	return nil
}

var mirrorHTTPClient = func() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	return &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many registry redirects")
		}
		if req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme {
			req.Header.Del("Authorization")
		}
		return nil
	}}
}()

type hostMirrorTransport struct {
	host      string
	transport *http.Transport
}

func (t hostMirrorTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme == "https" && req.URL.Host == t.host {
		return t.transport.RoundTrip(req)
	}
	return mirrorHTTPClient.Transport.RoundTrip(req)
}

func mirrorTLSTransport(directory string) (*http.Transport, error) {
	files, err := os.ReadDir(directory)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	for _, file := range files {
		path := filepath.Join(directory, file.Name())
		switch filepath.Ext(path) {
		case ".crt":
			if config.RootCAs == nil {
				config.RootCAs, err = x509.SystemCertPool()
				if err != nil {
					return nil, err
				}
			}
			pem, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			if !config.RootCAs.AppendCertsFromPEM(pem) {
				return nil, fmt.Errorf("invalid registry CA certificate %s", path)
			}
		case ".cert":
			cert, err := tls.LoadX509KeyPair(path, strings.TrimSuffix(path, ".cert")+".key")
			if err != nil {
				return nil, err
			}
			config.Certificates = append(config.Certificates, cert)
		}
	}
	transport := mirrorHTTPClient.Transport.(*http.Transport).Clone()
	transport.TLSClientConfig = config
	return transport, nil
}
