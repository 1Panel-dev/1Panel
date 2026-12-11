// Package dockerhub checks Docker Hub metadata without downloading image layers.
package dockerhub

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/distribution/reference"
)

const registryURL = "https://registry-1.docker.io"

var ErrRegistryUnreachable = errors.New("cannot reach registry")
var ErrRegistryUnavailable = errors.New("registry temporarily unavailable")
var ErrTagNotFound = errors.New("registry tag not found")
var ErrRateLimited = errors.New("registry rate limit exceeded (HTTP 429)")

// Reference only accepts tagged Docker Hub references. Digest pins are intentional.
func Reference(raw string) (string, string, bool) {
	if strings.HasPrefix(raw, "sha256:") {
		return "", "", false
	}
	ref, err := reference.ParseNormalizedNamed(raw)
	if err != nil || reference.Domain(ref) != "docker.io" {
		return "", "", false
	}
	if _, pinned := ref.(reference.Digested); pinned {
		return "", "", false
	}
	tagged := reference.TagNameOnly(ref).(reference.NamedTagged)
	return reference.Path(ref), tagged.Tag(), true
}

type Client struct {
	HTTP       *http.Client
	repository string
	token      string
	mirror     string
}

type Platform struct{ OS, Architecture, Variant string }
type Target struct {
	Tag             string
	Digest          string // Platform-specific manifest digest.
	ReferenceDigest string // Tag target: an image index or a single-platform manifest.
	ConfigDigest    string // Image configuration digest used by the classic Docker image store.
}

func New(ctx context.Context, repository, username, password string, httpClient *http.Client) (*Client, error) {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	c := &Client{HTTP: httpClient, repository: repository}
	endpoint := "https://auth.docker.io/token?service=registry.docker.io&scope=" + url.QueryEscape("repository:"+repository+":pull")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if username != "" {
		req.SetBasicAuth(username, password)
	}
	if err := c.loadToken(req); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Client) loadToken(req *http.Request) error {
	var body struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if _, err := c.readJSON(req, 1<<20, &body); err != nil {
		return err
	}
	c.token = body.Token
	if c.token == "" {
		c.token = body.AccessToken
	}
	if c.token == "" {
		return fmt.Errorf("%s returned an empty registry token", req.URL.Host)
	}
	return nil
}

func (c *Client) get(ctx context.Context, endpoint string, result interface{}) (http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	req.Header.Set("Accept", "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json")
	return c.readJSON(req, 16<<20, result)
}

func (c *Client) readJSON(req *http.Request, limit int64, result interface{}) (http.Header, error) {
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, err
		}
		var requestErr *url.Error
		if errors.As(err, &requestErr) {
			finalURL, parseErr := url.Parse(requestErr.URL)
			if parseErr == nil && (finalURL.Host != req.URL.Host || finalURL.Scheme != req.URL.Scheme) {
				return nil, err
			}
		}
		return nil, fmt.Errorf("%w: %w", ErrRegistryUnreachable, err)
	}
	defer resp.Body.Close()
	sameOrigin := resp.Request == nil || (resp.Request.URL.Host == req.URL.Host && resp.Request.URL.Scheme == req.URL.Scheme)
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		if sameOrigin {
			return nil, fmt.Errorf("%w: %s", ErrRateLimited, req.URL.Host)
		}
	case http.StatusUnauthorized, http.StatusNotFound:
		if sameOrigin {
			return nil, &registryStatusError{host: req.URL.Host, status: resp.StatusCode, challenges: resp.Header.Values("WWW-Authenticate")}
		}
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		if sameOrigin {
			return nil, fmt.Errorf("%w: %s: HTTP %d", ErrRegistryUnavailable, req.URL.Host, resp.StatusCode)
		}
	case http.StatusProxyAuthRequired:
		return nil, fmt.Errorf("%w: HTTP %d", ErrRegistryUnreachable, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", req.URL.Host, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		var netErr net.Error
		if sameOrigin && errors.As(err, &netErr) {
			return nil, fmt.Errorf("%w: %w", ErrRegistryUnreachable, err)
		}
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("registry response exceeds %d bytes", limit)
	}
	_, isManifest := result.(*manifest)
	if err := json.Unmarshal(body, result); err != nil {
		if c.mirror != "" && sameOrigin && isManifest {
			mediaType, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
			if strings.EqualFold(strings.TrimSpace(mediaType), "text/html") || strings.HasPrefix(http.DetectContentType(body), "text/html") {
				return nil, fmt.Errorf("%w: %s returned HTML for a manifest", ErrRegistryUnavailable, req.URL.Host)
			}
		}
		return resp.Header, err
	}
	if isManifest && resp.Header.Get("Docker-Content-Digest") == "" {
		resp.Header.Set("Docker-Content-Digest", fmt.Sprintf("sha256:%x", sha256.Sum256(body)))
	}
	return resp.Header, nil
}

func (c *Client) Tags(ctx context.Context) ([]string, error) {
	endpoint := registryURL + "/v2/" + c.repository + "/tags/list?n=1000"
	var tags []string
	for page := 0; page < 100; page++ {
		var body struct {
			Tags []string `json:"tags"`
		}
		headers, err := c.get(ctx, endpoint, &body)
		if err != nil {
			return nil, err
		}
		tags = append(tags, body.Tags...)
		link := headers.Get("Link")
		if link == "" {
			return tags, nil
		}
		start, end := strings.Index(link, "<"), strings.Index(link, ">")
		if start < 0 || end <= start {
			return nil, fmt.Errorf("invalid Docker Hub pagination")
		}
		base, _ := url.Parse(registryURL)
		next, err := base.Parse(link[start+1 : end])
		if err != nil || next.Scheme != "https" || next.Host != base.Host || next.Path != "/v2/"+c.repository+"/tags/list" {
			return nil, fmt.Errorf("invalid Docker Hub pagination URL")
		}
		endpoint = next.String()
	}
	return nil, fmt.Errorf("Docker Hub tag pagination limit exceeded")
}

type manifest struct {
	Config struct {
		Digest string `json:"digest"`
	} `json:"config"`
	Manifests []struct {
		Digest   string `json:"digest"`
		Platform struct {
			OS           string `json:"os"`
			Architecture string `json:"architecture"`
			Variant      string `json:"variant"`
		} `json:"platform"`
	} `json:"manifests"`
}

func (c *Client) Resolve(ctx context.Context, tag string, platform Platform) (Target, bool, error) {
	registry := registryURL
	if c.mirror != "" {
		registry = c.mirror
	}
	base := registry + "/v2/" + c.repository
	var m manifest
	headers, err := c.get(ctx, base+"/manifests/"+url.PathEscape(tag), &m)
	var statusErr *registryStatusError
	if errors.As(err, &statusErr) && statusErr.status == http.StatusNotFound {
		return Target{}, false, fmt.Errorf("%w: %w", ErrTagNotFound, err)
	}
	if err != nil {
		return Target{}, false, err
	}
	referenceDigest := headers.Get("Docker-Content-Digest")
	digest := referenceDigest
	if len(m.Manifests) > 0 {
		digest = ""
		for _, item := range m.Manifests {
			if item.Platform.OS == platform.OS && item.Platform.Architecture == platform.Architecture && normalizedVariant(platform.Architecture, item.Platform.Variant) == normalizedVariant(platform.Architecture, platform.Variant) {
				digest = item.Digest
				break
			}
		}
		if digest == "" {
			return Target{}, false, nil
		}
		m = manifest{}
		if _, err := c.get(ctx, base+"/manifests/"+url.PathEscape(digest), &m); err != nil {
			return Target{}, false, err
		}
	}
	if m.Config.Digest == "" {
		return Target{}, false, fmt.Errorf("unsupported Docker Hub manifest")
	}
	// Validate single-platform manifests too; classic Docker image IDs use the config digest.
	var config struct {
		OS           string `json:"os"`
		Architecture string `json:"architecture"`
		Variant      string `json:"variant"`
	}
	if _, err := c.get(ctx, base+"/blobs/"+url.PathEscape(m.Config.Digest), &config); err != nil {
		return Target{}, false, err
	}
	if config.OS != platform.OS || config.Architecture != platform.Architecture || (platform.Variant != "" && config.Variant != "" && config.Variant != platform.Variant) {
		return Target{}, false, nil
	}
	return Target{Tag: tag, Digest: digest, ReferenceDigest: referenceDigest, ConfigDigest: m.Config.Digest}, true, nil
}

var versionPattern = regexp.MustCompile(`^v?(\d+)\.(\d+)(?:\.(\d+))?(-[a-zA-Z][a-zA-Z0-9_.-]*)?$`)
var prereleasePattern = regexp.MustCompile(`(?i)(^|[-_.])(alpha|beta|rc|dev|nightly|edge|test|unstable|preview)([0-9_.-]|$)`)

type version struct {
	numbers [3]uint64
	parts   int
	variant string
}

func parseVersion(tag string) (version, bool) {
	m := versionPattern.FindStringSubmatch(tag)
	if m == nil || prereleasePattern.MatchString(m[4]) {
		return version{}, false
	}
	v := version{parts: 2, variant: m[4]}
	for i := 0; i < 3; i++ {
		if m[i+1] != "" {
			n, err := strconv.ParseUint(m[i+1], 10, 64)
			if err != nil {
				return version{}, false
			}
			v.numbers[i] = n
		}
	}
	if m[3] != "" {
		v.parts = 3
	}
	return v, true
}
func greater(a, b version) bool {
	for i := 0; i < 3; i++ {
		if a.numbers[i] != b.numbers[i] {
			return a.numbers[i] > b.numbers[i]
		}
	}
	return false
}

// Candidates preserves the current tag's major version, variant and precision. Unknown/floating
// tags are checked only for content changes, never guessed from upload dates.
func Candidates(current string, tags []string) []string {
	baseline, ok := parseVersion(current)
	if !ok {
		return []string{current}
	}
	type candidate struct {
		tag     string
		version version
	}
	candidates := []candidate{}
	seen := map[string]bool{}
	for _, tag := range tags {
		v, valid := parseVersion(tag)
		if valid && v.numbers[0] == baseline.numbers[0] && v.parts == baseline.parts && v.variant == baseline.variant && greater(v, baseline) && !seen[tag] {
			candidates = append(candidates, candidate{tag: tag, version: v})
			seen[tag] = true
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.version.numbers == b.version.numbers {
			return a.tag < b.tag
		}
		return greater(a.version, b.version)
	})
	result := make([]string, 0, len(candidates)+1)
	for _, candidate := range candidates {
		result = append(result, candidate.tag)
	}

	return append(result, current)
}

func NeedsTags(tag string) bool { _, ok := parseVersion(tag); return ok }

func normalizedVariant(architecture, variant string) string {
	if architecture == "arm64" && variant == "" {
		return "v8"
	}
	return variant
}
