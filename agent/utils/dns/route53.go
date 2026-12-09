package dns

import (
	"bytes"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	route53Host    = "route53.amazonaws.com"
	route53Region  = "us-east-1" // Route 53 is a global service signed with us-east-1
	route53Service = "route53"
	route53Version = "2013-04-01"
	route53NS      = "https://route53.amazonaws.com/doc/2013-04-01/"
)

type route53Client struct {
	accessKey string
	secretKey string
}

func newRoute53(auth map[string]string) *route53Client {
	return &route53Client{accessKey: auth["accessKey"], secretKey: auth["secretKey"]}
}

type r53Error struct {
	Error struct {
		Code    string `xml:"Code"`
		Message string `xml:"Message"`
	} `xml:"Error"`
}

func (c *route53Client) call(method, path string, query map[string]string, payload []byte, out interface{}) error {
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	date := now.Format("20060102")

	keys := make([]string, 0, len(query))
	for k := range query {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, aliEscape(k)+"="+aliEscape(query[k]))
	}
	canonicalQuery := strings.Join(pairs, "&")

	payloadHash := sha256Hex(string(payload))
	canonicalHeaders := "host:" + route53Host + "\n" + "x-amz-date:" + amzDate + "\n"
	signedHeaders := "host;x-amz-date"
	canonicalRequest := method + "\n" + path + "\n" + canonicalQuery + "\n" + canonicalHeaders + "\n" + signedHeaders + "\n" + payloadHash
	scope := date + "/" + route53Region + "/" + route53Service + "/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex(canonicalRequest)
	kDate := hmacSHA256([]byte("AWS4"+c.secretKey), date)
	kRegion := hmacSHA256(kDate, route53Region)
	kService := hmacSHA256(kRegion, route53Service)
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))
	authorization := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		c.accessKey, scope, signedHeaders, signature)

	target := "https://" + route53Host + path
	if canonicalQuery != "" {
		target += "?" + canonicalQuery
	}
	req, err := http.NewRequest(method, target, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Host", route53Host)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("Authorization", authorization)
	if len(payload) > 0 {
		req.Header.Set("Content-Type", "application/xml")
	}
	body, status, err := doRequest(req)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		var e r53Error
		if xml.Unmarshal(body, &e) == nil && e.Error.Code != "" {
			return fmt.Errorf("route53: %s: %s", e.Error.Code, e.Error.Message)
		}
		return fmt.Errorf("route53: status %d: %s", status, truncate(string(body), 300))
	}
	if out != nil {
		return xml.Unmarshal(body, out)
	}
	return nil
}

type r53Zones struct {
	HostedZones []struct {
		ID   string `xml:"Id"`
		Name string `xml:"Name"`
	} `xml:"HostedZones>HostedZone"`
	IsTruncated bool   `xml:"IsTruncated"`
	NextMarker  string `xml:"NextMarker"`
}

func (c *route53Client) ListZones() ([]Zone, error) {
	var zones []Zone
	marker := ""
	for {
		query := map[string]string{"maxitems": "100"}
		if marker != "" {
			query["marker"] = marker
		}
		var resp r53Zones
		if err := c.call("GET", "/"+route53Version+"/hostedzone", query, nil, &resp); err != nil {
			return nil, err
		}
		for _, z := range resp.HostedZones {
			zones = append(zones, Zone{
				ID:   strings.TrimPrefix(z.ID, "/hostedzone/"),
				Name: strings.TrimSuffix(z.Name, "."),
			})
		}
		if !resp.IsTruncated || resp.NextMarker == "" {
			break
		}
		marker = resp.NextMarker
	}
	return zones, nil
}

type r53RecordSet struct {
	r53SetToSend
	SetIdentifier string `xml:"SetIdentifier"`
	AliasTarget   *struct {
		DNSName string `xml:"DNSName"`
	} `xml:"AliasTarget"`
	MultiValueAnswer bool `xml:"MultiValueAnswer"`
	// Refuse edits when AWS returns attributes the change request cannot preserve.
	Other []xml.Name `xml:",any"`
}

func (s r53RecordSet) readOnly() bool {
	return s.AliasTarget != nil || s.SetIdentifier != "" || s.MultiValueAnswer || len(s.Other) > 0
}

type r53RecordSets struct {
	Sets                 []r53RecordSet `xml:"ResourceRecordSets>ResourceRecordSet"`
	IsTruncated          bool           `xml:"IsTruncated"`
	NextRecordName       string         `xml:"NextRecordName"`
	NextRecordType       string         `xml:"NextRecordType"`
	NextRecordIdentifier string         `xml:"NextRecordIdentifier"`
}

func r53Unescape(name string) string {
	return strings.ReplaceAll(name, `\052`, "*")
}

func (c *route53Client) recordSetsPage(zone Zone, query map[string]string) (r53RecordSets, error) {
	var resp r53RecordSets
	path := "/" + route53Version + "/hostedzone/" + url.PathEscape(zone.ID) + "/rrset"
	err := c.call("GET", path, query, nil, &resp)
	return resp, err
}

func r53ID(fqdn, recordType string) string {
	return recordType + "|" + strings.TrimSuffix(strings.ToLower(fqdn), ".")
}

func (s r53RecordSet) record(zone Zone) Record {
	name := r53Unescape(s.Name)
	r := Record{
		ID:              r53ID(name, s.Type),
		Name:            toRelative(name, zone.Name),
		Type:            s.Type,
		TTL:             s.TTL,
		TTLSet:          s.AliasTarget == nil,
		ReadOnly:        s.readOnly(),
		DeleteProtected: s.isApexAuthority(zone.Name),
		SetIdentifier:   s.SetIdentifier,
		Alias:           s.AliasTarget != nil,
	}
	if r.ReadOnly {
		r.ID += "|" + s.SetIdentifier
	}
	if s.AliasTarget != nil {
		r.Value = s.AliasTarget.DNSName
	} else {
		values := make([]string, 0, len(s.Records))
		for _, v := range s.Records {
			values = append(values, v.Value)
		}
		r.Value = strings.Join(values, "\n")
		// Each MX target carries its own priority in Value. A single target also fits Priority.
		if s.Type == "MX" && len(values) == 1 {
			fields := strings.Fields(values[0])
			if len(fields) == 2 {
				if priority, err := strconv.ParseUint(fields[0], 10, 16); err == nil {
					r.Priority = int(priority)
				}
			}
		}
	}
	return r
}

func (c *route53Client) ListRecords(zone Zone) ([]Record, error) {
	records := make([]Record, 0)
	query := map[string]string{"maxitems": "300"}
	seen := make(map[[3]string]bool)
	for {
		resp, err := c.recordSetsPage(zone, query)
		if err != nil {
			return nil, err
		}
		for _, s := range resp.Sets {
			records = append(records, s.record(zone))
		}
		if !resp.IsTruncated {
			return records, nil
		}
		cursor := [3]string{resp.NextRecordName, resp.NextRecordType, resp.NextRecordIdentifier}
		if resp.NextRecordName == "" || resp.NextRecordType == "" || seen[cursor] {
			return nil, fmt.Errorf("route53: invalid record pagination cursor")
		}
		seen[cursor] = true
		query = map[string]string{"maxitems": "300", "name": resp.NextRecordName, "type": resp.NextRecordType}
		if resp.NextRecordIdentifier != "" {
			query["identifier"] = resp.NextRecordIdentifier
		}
	}
}

type r53Change struct {
	Action    string       `xml:"Action"`
	RecordSet r53SetToSend `xml:"ResourceRecordSet"`
}

type r53SetToSend struct {
	Name    string      `xml:"Name"`
	Type    string      `xml:"Type"`
	TTL     int         `xml:"TTL"`
	Records []r53Record `xml:"ResourceRecords>ResourceRecord"`
}

type r53Record struct {
	Value string `xml:"Value"`
}

type r53ChangeRequest struct {
	XMLName xml.Name    `xml:"https://route53.amazonaws.com/doc/2013-04-01/ ChangeResourceRecordSetsRequest"`
	Changes []r53Change `xml:"ChangeBatch>Changes>Change"`
}

func r53Values(r Record) []r53Record {
	var out []r53Record
	for _, line := range strings.Split(r.Value, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch r.Type {
		case "TXT", "SPF":
			if !strings.HasPrefix(line, `"`) {
				line = `"` + strings.ReplaceAll(line, `"`, `\"`) + `"`
			}
		case "MX":
			if len(strings.Fields(line)) == 1 {
				line = strconv.Itoa(max(r.Priority, 0)) + " " + line
			}
		}
		out = append(out, r53Record{Value: line})
	}
	return out
}

func r53SetFrom(zone Zone, r Record) r53SetToSend {
	ttl := r.TTL
	if ttl < 0 || (ttl == 0 && !r.TTLSet) {
		ttl = 300
	}
	return r53SetToSend{
		Name:    toFQDN(r.Name, zone.Name),
		Type:    r.Type,
		TTL:     ttl,
		Records: r53Values(r),
	}
}

func (c *route53Client) change(zone Zone, changes []r53Change) error {
	data, err := xml.Marshal(r53ChangeRequest{Changes: changes})
	if err != nil {
		return err
	}
	payload := append([]byte(xml.Header), data...)
	path := "/" + route53Version + "/hostedzone/" + url.PathEscape(zone.ID) + "/rrset"
	return c.call("POST", path, nil, payload, nil)
}

func (c *route53Client) CreateRecord(zone Zone, r Record) error {
	set := r53SetFrom(zone, r)
	if len(set.Records) == 0 {
		return fmt.Errorf("route53: record value is required")
	}
	return c.change(zone, []r53Change{{Action: "CREATE", RecordSet: set}})
}

func (c *route53Client) UpdateRecord(zone Zone, r Record) error {
	set := r53SetFrom(zone, r)
	if len(set.Records) == 0 {
		return fmt.Errorf("route53: record value is required")
	}
	newID := r53ID(set.Name, set.Type)
	oldID := r.ID
	if oldID == "" {
		oldID = newID
	}
	old, err := c.findEditableSet(zone, oldID)
	if err != nil {
		return err
	}
	protected, err := c.deleteProtected(zone, old)
	if err != nil {
		return err
	}
	if protected {
		if r53ID(r53Unescape(old.Name), old.Type) != newID {
			return fmt.Errorf("route53: cannot rename or change the type of an apex %s record", old.Type)
		}
		// The zone's own NS and SOA cannot be deleted, even in a change batch.
		return c.change(zone, []r53Change{{Action: "UPSERT", RecordSet: set}})
	}
	// Matching the old set exactly also protects against concurrent changes to its routing policy.
	return c.change(zone, []r53Change{
		{Action: "DELETE", RecordSet: old.r53SetToSend},
		{Action: "CREATE", RecordSet: set},
	})
}

func (c *route53Client) findEditableSet(zone Zone, id string) (r53RecordSet, error) {
	recordType, name, ok := strings.Cut(id, "|")
	if !ok || recordType == "" || name == "" {
		return r53RecordSet{}, fmt.Errorf("route53: invalid record id %q", id)
	}
	if strings.Contains(name, "|") {
		return r53RecordSet{}, fmt.Errorf("route53: record is read-only")
	}
	resp, err := c.recordSetsPage(zone, map[string]string{"name": name, "type": recordType, "maxitems": "1"})
	if err != nil {
		return r53RecordSet{}, err
	}
	if len(resp.Sets) > 0 {
		s := resp.Sets[0]
		if r53ID(r53Unescape(s.Name), s.Type) == r53ID(name, recordType) {
			if s.readOnly() {
				return r53RecordSet{}, fmt.Errorf("route53: record is read-only")
			}
			return s, nil
		}
	}
	return r53RecordSet{}, fmt.Errorf("route53: record %s %s not found", recordType, name)
}

func (s r53RecordSet) isApexAuthority(zoneName string) bool {
	return (s.Type == "NS" || s.Type == "SOA") && strings.EqualFold(strings.TrimSuffix(s.Name, "."), strings.TrimSuffix(zoneName, "."))
}

func (c *route53Client) deleteProtected(zone Zone, s r53RecordSet) (bool, error) {
	if s.Type != "NS" && s.Type != "SOA" {
		return false, nil
	}
	// Route 53 lists the apex first. Check the actual zone instead of the caller's zone name.
	resp, err := c.recordSetsPage(zone, map[string]string{"maxitems": "1"})
	if err != nil {
		return false, err
	}
	if len(resp.Sets) == 0 || resp.Sets[0].Name == "" {
		return false, fmt.Errorf("route53: missing zone apex")
	}
	return s.isApexAuthority(resp.Sets[0].Name), nil
}

func (c *route53Client) DeleteRecord(zone Zone, r Record) error {
	old, err := c.findEditableSet(zone, r.ID)
	if err != nil {
		return err
	}
	protected, err := c.deleteProtected(zone, old)
	if err != nil {
		return err
	}
	if protected {
		return fmt.Errorf("route53: cannot delete the apex %s record", old.Type)
	}
	return c.change(zone, []r53Change{{Action: "DELETE", RecordSet: old.r53SetToSend}})
}
