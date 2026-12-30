// Package dns manages DNS records at third-party DNS providers.
package dns

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/buserr"
)

type Zone struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	CommentLimit int    `json:"commentLimit,omitempty"`
}

type Record struct {
	Revision        string `json:"revision,omitempty"`
	ID              string `json:"id"`
	Name            string `json:"name"` // host relative to the zone, "@" for the apex
	Type            string `json:"type"`
	Value           string `json:"value"`
	TTL             int    `json:"ttl"`
	TTLSet          bool   `json:"-"` // distinguishes an explicit zero from the provider default
	Priority        int    `json:"priority"`
	Proxied         bool   `json:"proxied"`
	Remark          string `json:"remark"`
	Line            string `json:"line,omitempty"`
	Status          string `json:"status,omitempty"`
	Alias           bool   `json:"alias,omitempty"`
	SetIdentifier   string `json:"setIdentifier,omitempty"`
	ReadOnly        bool   `json:"readOnly,omitempty"`
	DeleteProtected bool   `json:"deleteProtected,omitempty"`
}

type Client interface {
	ListZones() ([]Zone, error)
	ListRecords(zone Zone) ([]Record, error)
	CreateRecord(zone Zone, record Record) error
	UpdateRecord(zone Zone, record Record) error
	DeleteRecord(zone Zone, record Record) error
}

var providers = map[string]func(map[string]string) (Client, error){
	"HuaweiCloud":  newHuaweiCloud,
	"CloudFlare":   func(auth map[string]string) (Client, error) { return newCloudflare(auth), nil },
	"AliYun":       func(auth map[string]string) (Client, error) { return newAliDNS(auth), nil },
	"AWSRoute53":   func(auth map[string]string) (Client, error) { return newRoute53(auth), nil },
	"TencentCloud": func(auth map[string]string) (Client, error) { return newTencent(auth), nil },
}

// SupportedTypes lists providers that support DNS record management.
var SupportedTypes = slices.Sorted(maps.Keys(providers))

func IsSupported(dnsType string) bool { return providers[dnsType] != nil }

func NewClient(dnsType string, auth map[string]string) (Client, error) {
	create := providers[dnsType]
	if create == nil {
		return nil, buserr.New("ErrDnsRecordUnsupported")
	}
	return create(auth)
}

var httpClient = &http.Client{Timeout: 30 * time.Second}

func doRequest(req *http.Request) ([]byte, int, error) {
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

func doJSON(method, url string, headers map[string]string, payload interface{}, out interface{}) error {
	var reader io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		return err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	body, status, err := doRequest(req)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("request failed with status %d: %s", status, truncate(string(body), 300))
	}
	if out != nil && len(body) > 0 {
		return json.Unmarshal(body, out)
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// toRelative converts an FQDN into a host relative to the zone ("@" for apex).
func toRelative(fqdn, zone string) string {
	fqdn = strings.TrimSuffix(strings.ToLower(fqdn), ".")
	zone = strings.TrimSuffix(strings.ToLower(zone), ".")
	if fqdn == zone {
		return "@"
	}
	return strings.TrimSuffix(fqdn, "."+zone)
}

// toFQDN converts a relative host into an FQDN inside the zone.
func toFQDN(host, zone string) string {
	host = strings.TrimSuffix(host, ".")
	zone = strings.TrimSuffix(zone, ".")
	if host == "" || host == "@" {
		return zone
	}
	if host == zone || strings.HasSuffix(host, "."+zone) {
		return host
	}
	return host + "." + zone
}
