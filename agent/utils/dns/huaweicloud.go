package dns

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huaweicloud/huaweicloud-sdk-go-v3/core/auth/basic"
	"github.com/huaweicloud/huaweicloud-sdk-go-v3/core/config"
	"github.com/huaweicloud/huaweicloud-sdk-go-v3/core/request"
	"github.com/huaweicloud/huaweicloud-sdk-go-v3/core/response"
	"github.com/huaweicloud/huaweicloud-sdk-go-v3/core/sdkerr"
	hwdns "github.com/huaweicloud/huaweicloud-sdk-go-v3/services/dns/v2"
	"github.com/huaweicloud/huaweicloud-sdk-go-v3/services/dns/v2/model"
	"github.com/huaweicloud/huaweicloud-sdk-go-v3/services/dns/v2/region"
)

type huaweiClient struct{ api *hwdns.DnsClient }

func newHuaweiCloud(auth map[string]string) (Client, error) {
	id := strings.TrimSpace(auth["region"])
	if id == "" {
		id = "cn-north-1"
	}
	if !huaweiID.MatchString(id) {
		return nil, errors.New("invalid Huawei DNS region")
	}
	reg, err := region.SafeValueOf(id)
	if err != nil {
		return nil, err
	}
	if len(reg.Endpoints) == 0 || reg.Endpoints[0] != "https://dns."+id+".myhuaweicloud.com" {
		return nil, errors.New("invalid Huawei DNS region endpoint")
	}
	// Like the other providers, allow construction before credentials are configured.
	if auth["accessKey"] == "" || auth["secretKey"] == "" {
		return &huaweiClient{}, nil
	}
	return huaweiEndpoint(reg.Endpoints[0], auth["accessKey"], auth["secretKey"])
}

// Keep provider diagnostics traceable without returning raw authorization details.
type huaweiErrorHandler struct{}

func (huaweiErrorHandler) HandleError(_ *request.DefaultHttpRequest, resp *response.DefaultHttpResponse) error {
	if resp.GetStatusCode() >= 200 && resp.GetStatusCode() < 300 {
		return nil
	}
	if resp.GetStatusCode() < 400 {
		return fmt.Errorf("unexpected Huawei DNS HTTP status %d", resp.GetStatusCode())
	}
	e := sdkerr.NewServiceResponseError(resp.Response)
	return fmt.Errorf("Huawei DNS HTTP %d (code %s, request ID %s)", e.StatusCode, e.ErrorCode, e.RequestId)
}

func huaweiEndpoint(endpoint, ak, sk string) (*huaweiClient, error) {
	creds, err := basic.NewCredentialsBuilder().WithAk(ak).WithSk(sk).SafeBuild()
	if err != nil {
		return nil, err
	}
	// Public DNS does not require an IAM project lookup.
	hc, err := hwdns.DnsClientBuilder().WithCredential(creds).WithEndpoint(endpoint).
		WithErrorHandler(huaweiErrorHandler{}).WithHttpConfig(config.DefaultHttpConfig().WithTimeout(30 * time.Second)).SafeBuild()
	if err != nil {
		return nil, err
	}
	return &huaweiClient{api: hwdns.NewDnsClient(hc)}, nil
}

const huaweiPageSize int32 = 100

// IDs are path segments in signed SDK requests.
var huaweiID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

// Every record operation checks the public zone before issuing a record request.
func (c *huaweiClient) publicZones(req *model.ListPublicZonesRequest) (*model.ListPublicZonesResponse, error) {
	if c.api == nil {
		return nil, errors.New("missing Huawei DNS credentials")
	}
	return c.api.ListPublicZones(req)
}

func (c *huaweiClient) ListZones() ([]Zone, error) {
	zones := []Zone{}
	for offset := int32(0); ; offset += huaweiPageSize {
		res, err := c.publicZones(&model.ListPublicZonesRequest{Type: new("public"), Limit: new(huaweiPageSize), Offset: &offset})
		if err != nil {
			return nil, err
		}
		if res.Zones == nil {
			return zones, nil
		}
		for _, z := range *res.Zones {
			if z.Id != nil && z.Name != nil && (z.ZoneType == nil || *z.ZoneType == "public") {
				zones = append(zones, Zone{ID: *z.Id, Name: strings.TrimSuffix(*z.Name, ".")})
			}
		}
		if len(*res.Zones) < int(huaweiPageSize) {
			return zones, nil
		}
	}
}

var huaweiTypes = []string{"A", "AAAA", "CNAME", "TXT", "MX", "NS", "SRV", "CAA"}

func hwValue[T any](v *T) (zero T) {
	if v != nil {
		return *v
	}
	return zero
}

func huaweiReadOnly(typ, name, status string, system, alias bool) bool {
	return system || alias || !slices.Contains(huaweiTypes, typ) || (typ == "NS" && name == "@") ||
		(status != "ACTIVE" && status != "ENABLE" && status != "DISABLE")
}

// Record-set endpoints also accept private zones. Check the public zone
// by ID and name on the server, even when the request skips the UI.
func (c *huaweiClient) checkZone(z Zone) error {
	if !huaweiID.MatchString(z.ID) || strings.TrimSuffix(z.Name, ".") == "" {
		return errors.New("invalid Huawei DNS zone")
	}
	res, err := c.publicZones(&model.ListPublicZonesRequest{Type: new("public"), Id: &z.ID})
	if err != nil {
		return err
	}
	for _, zone := range hwValue(res.Zones) {
		if hwValue(zone.Id) == z.ID && strings.EqualFold(strings.TrimSuffix(hwValue(zone.Name), "."), strings.TrimSuffix(z.Name, ".")) &&
			(zone.ZoneType == nil || *zone.ZoneType == "public") {
			return nil
		}
	}
	return errors.New("Huawei DNS public zone mismatch")
}

// Keep a record set together, including weighted sets sharing a name and line.
func (c *huaweiClient) ListRecords(zone Zone) ([]Record, error) {
	if err := c.checkZone(zone); err != nil {
		return nil, err
	}
	records := []Record{}
	for offset := int32(0); ; offset += huaweiPageSize {
		res, err := c.api.ShowRecordSetByZone(&model.ShowRecordSetByZoneRequest{ZoneId: zone.ID, Limit: new(huaweiPageSize), Offset: &offset})
		if err != nil {
			return nil, err
		}
		if res.Recordsets == nil {
			return records, nil
		}
		for _, s := range *res.Recordsets {
			r := Record{
				ID: hwValue(s.Id), Revision: hwValue(s.UpdatedAt), Name: toRelative(hwValue(s.Name), zone.Name),
				Type: hwValue(s.Type), TTL: int(hwValue(s.Ttl)), Value: strings.Join(hwValue(s.Records), "\n"),
				Line: hwValue(s.Line), Status: hwValue(s.Status), Remark: hwValue(s.Description),
			}
			if r.Status == "ACTIVE" {
				r.Status = "ENABLE"
			}
			if s.AliasTarget != nil {
				r.Alias = true
				r.Value = hwValue(s.AliasTarget.ResourceDomainName)
			}
			r.ReadOnly = r.ID == "" || huaweiReadOnly(r.Type, r.Name, r.Status, hwValue(s.Default), r.Alias)
			records = append(records, r)
		}
		if len(*res.Recordsets) < int(huaweiPageSize) {
			return records, nil
		}
	}
}

func huaweiValues(r Record) ([]string, error) {
	if !slices.Contains(huaweiTypes, r.Type) {
		return nil, fmt.Errorf("unsupported Huawei DNS record type %q", r.Type)
	}
	var values []string
	for line := range strings.SplitSeq(r.Value, "\n") {
		v := strings.TrimSpace(line)
		if v == "" {
			continue
		}
		switch r.Type {
		case "TXT":
			if !strings.HasPrefix(v, "\"") {
				v = strconv.Quote(v)
			}
		case "CNAME", "NS", "MX", "SRV":
			if !strings.HasSuffix(v, ".") {
				v += "."
			}
		}
		values = append(values, v)
	}
	if len(values) == 0 {
		return nil, errors.New("empty Huawei DNS record set")
	}
	return values, nil
}

// Creation and replacement use the same validation and DNS wire values.
func huaweiRecordSet(z Zone, r Record) (*model.UpdateRecordSetsReq, error) {
	host := strings.ToLower(strings.TrimSpace(r.Name))
	zone := strings.ToLower(strings.TrimSuffix(z.Name, "."))
	if strings.HasSuffix(host, ".") && host != zone+"." && !strings.HasSuffix(host, "."+zone+".") {
		return nil, errors.New("Huawei DNS record outside zone")
	}
	name := toFQDN(host, zone) + "."
	if r.Type == "NS" && toRelative(name, z.Name) == "@" {
		return nil, errors.New("cannot replace Huawei DNS apex nameservers")
	}
	values, err := huaweiValues(r)
	if err != nil {
		return nil, err
	}
	set := &model.UpdateRecordSetsReq{Name: name, Type: r.Type, Records: &values}
	if !r.TTLSet && r.TTL <= 0 {
		return set, nil
	}
	if r.TTL < 1 || r.TTL > 2147483647 {
		return nil, errors.New("invalid Huawei DNS TTL")
	}
	set.Ttl = new(int32(r.TTL))
	return set, nil
}

func (c *huaweiClient) CreateRecord(z Zone, r Record) error {
	set, err := huaweiRecordSet(z, r)
	if err != nil {
		return err
	}
	if err := c.checkZone(z); err != nil {
		return err
	}
	_, err = c.api.CreateRecordSetWithLine(&model.CreateRecordSetWithLineRequest{ZoneId: z.ID, Body: &model.CreateRecordSetWithLineRequestBody{
		Name: set.Name, Type: set.Type, Ttl: set.Ttl, Records: set.Records, Line: new("default_view"),
	}})
	return err
}

func (c *huaweiClient) editable(z Zone, r Record) (*model.ShowRecordSetWithLineResponse, error) {
	id := r.ID
	if !huaweiID.MatchString(id) {
		return nil, errors.New("invalid Huawei DNS zone or record set ID")
	}
	if err := c.checkZone(z); err != nil {
		return nil, err
	}
	s, err := c.api.ShowRecordSetWithLine(&model.ShowRecordSetWithLineRequest{ZoneId: z.ID, RecordsetId: id})
	if err != nil {
		return nil, err
	}
	if r.Revision != hwValue(s.UpdatedAt) {
		return nil, errors.New("Huawei DNS record set has changed, refresh before retrying")
	}
	if s.ZoneName != nil && toRelative(*s.ZoneName, z.Name) != "@" {
		return nil, errors.New("Huawei DNS zone mismatch")
	}
	name := toRelative(hwValue(s.Name), z.Name)
	if hwValue(s.Id) != id || hwValue(s.ZoneId) != z.ID ||
		huaweiReadOnly(hwValue(s.Type), name, hwValue(s.Status), hwValue(s.Default), s.AliasTarget != nil) {
		return nil, errors.New("read-only Huawei DNS record set")
	}
	return s, nil
}

func (c *huaweiClient) UpdateRecord(z Zone, r Record) error {
	set, err := huaweiRecordSet(z, r)
	if err != nil {
		return err
	}
	s, err := c.editable(z, r)
	if err != nil {
		return err
	}
	set.Description, set.Weight = s.Description, s.Weight
	if set.Ttl == nil {
		set.Ttl = s.Ttl
	}
	_, err = c.api.UpdateRecordSets(&model.UpdateRecordSetsRequest{ZoneId: z.ID, RecordsetId: r.ID, Body: set})
	return err
}

func (c *huaweiClient) DeleteRecord(z Zone, r Record) error {
	if _, err := c.editable(z, r); err != nil {
		return err
	}
	_, err := c.api.DeleteRecordSets(&model.DeleteRecordSetsRequest{ZoneId: z.ID, RecordsetId: r.ID})
	return err
}
