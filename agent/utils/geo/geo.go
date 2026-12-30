package geo

import (
	"net"
	"path"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/oschwald/maxminddb-golang"
)

var carrierNATNet = &net.IPNet{
	IP:   net.IPv4(100, 64, 0, 0),
	Mask: net.CIDRMask(10, 32),
}

type Location struct {
	En string `maxminddb:"en"`
	Zh string `maxminddb:"zh"`
}

type LocationRes struct {
	Iso       string   `maxminddb:"iso"`
	Country   Location `maxminddb:"country"`
	Latitude  float64  `maxminddb:"latitude"`
	Longitude float64  `maxminddb:"longitude"`
	Province  Location `maxminddb:"province"`
}

func NewGeo() (*maxminddb.Reader, error) {
	geoPath := path.Join(global.Dir.DataDir, "geo", "GeoIP.mmdb")
	return maxminddb.Open(geoPath)
}

// LookupPublicIP leaves unmapped and non-public addresses outside regional allowlists.
func LookupPublicIP(reader *maxminddb.Reader, addr net.IP) LocationRes {
	if reader == nil || !addr.IsGlobalUnicast() || addr.IsPrivate() || carrierNATNet.Contains(addr) {
		return LocationRes{}
	}
	var location LocationRes
	if err := reader.Lookup(addr, &location); err != nil {
		return LocationRes{}
	}
	return location
}

type RegionRule struct {
	country  string
	province string
}

func ParseRegionRule(raw string) (RegionRule, bool) {
	country, province, hasProvince := strings.Cut(raw, "/")
	rule := RegionRule{country: strings.TrimSpace(country), province: strings.TrimSpace(province)}
	// Never turn an unsupported city rule into a province-wide exception.
	if rule.country == "" || (hasProvince && rule.province == "") ||
		strings.Contains(province, "/") || strings.ContainsAny(raw, "*,，、;；／\r\n") {
		return RegionRule{}, false
	}
	return rule, true
}

func (r RegionRule) Matches(loc LocationRes) bool {
	if r.country == "" || (!strings.EqualFold(r.country, loc.Iso) && !loc.Country.matches(r.country)) {
		return false
	}
	return r.province == "" || loc.Province.matches(r.province)
}

func (loc Location) matches(name string) bool {
	return name == loc.Zh || strings.EqualFold(name, loc.En)
}

func (loc LocationRes) Name(lang string) string {
	if strings.HasPrefix(lang, "zh") && loc.Country.Zh != "" {
		return strings.TrimSpace(loc.Country.Zh + " " + loc.Province.Zh)
	}
	return strings.TrimSpace(loc.Country.En + " " + loc.Province.En)
}

// GetIPLocation resolves known address ranges without a database. A nil reader
// leaves other locations empty; the caller owns the database reader.
func GetIPLocation(reader *maxminddb.Reader, ip, lang string) (string, error) {
	ipNet := net.ParseIP(ip)
	if carrierNATNet.Contains(ipNet) {
		if lang == "zh" {
			return "运营商级NAT", nil
		}
		return "Carrier-grade NAT", nil
	}

	if reader == nil {
		return "", nil
	}
	var geoLocation LocationRes
	if err := reader.Lookup(ipNet, &geoLocation); err != nil {
		return "", err
	}
	if lang == "zh" {
		return geoLocation.Country.Zh + " " + geoLocation.Province.Zh, nil
	}
	return geoLocation.Country.En + " " + geoLocation.Province.En, nil
}
