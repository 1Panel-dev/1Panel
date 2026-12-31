package service

import (
	"fmt"
	"path"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/utils/nginx/components"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx/parser"
)

// The configuration parser can panic on a malformed directive. An invalid or
// hand-maintained site must not terminate the agent's background upgrade.
func parsePathAuthConfig(content []byte) (cfg *components.Config, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("cannot parse nginx configuration: %v", v)
		}
	}()
	return parser.NewStringParser(string(content)).Parse()
}

func managedPathAuthLocation(cfg *components.Config) (*components.Location, error) {
	if cfg == nil || cfg.Block == nil {
		return nil, fmt.Errorf("expected a path authentication location")
	}
	var loc *components.Location
	for _, d := range cfg.Directives {
		if _, ok := d.(*components.Comment); ok {
			continue
		}
		item, ok := d.(*components.Location)
		if !ok || loc != nil {
			return nil, fmt.Errorf("unexpected directive at line %d", d.GetLine())
		}
		loc = item
	}
	if loc == nil {
		return nil, fmt.Errorf("missing path authentication location")
	}
	return loc, nil
}

func singlePathAuthServer(cfg *components.Config) (*components.Server, error) {
	var server *components.Server
	for _, directive := range cfg.Directives {
		if directive.GetName() != "server" {
			continue
		}
		candidate, ok := directive.(*components.Server)
		if !ok || candidate == nil {
			return nil, fmt.Errorf("invalid site server")
		}
		if server != nil {
			return nil, fmt.Errorf("ambiguous site server at line %d", directive.GetLine())
		}
		server = candidate
	}
	if server == nil {
		return nil, fmt.Errorf("missing site server")
	}
	return server, nil
}

func validateManagedPathAuthConfig(cfg *components.Config, alias, name string, server *components.Server) (*components.Location, error) {
	loc, err := managedPathAuthLocation(cfg)
	if err != nil {
		return nil, err
	}
	switch loc.Modifier {
	case "^~":
		if !strings.HasPrefix(loc.Match, "/") {
			return nil, fmt.Errorf("unexpected directory match on line %d", loc.Line)
		}
	case "~*":
		if !strings.HasPrefix(loc.Match, "^") {
			return nil, fmt.Errorf("unexpected regular expression on line %d", loc.Line)
		}
	default:
		return nil, fmt.Errorf("unrecognized location modifier on line %d", loc.Line)
	}
	passFile := path.Join("/www/sites", alias, "path_auth/pass", name+".pass")
	realm, credentials := 0, 0
	var proxy []components.IDirective
	for _, d := range loc.Directives {
		if pathAuthProxyDirective(d) {
			proxy = append(proxy, d)
			continue
		}
		params := d.GetParameters()
		switch d.GetName() {
		case "":
			if _, ok := d.(*components.Comment); ok {
				continue
			}
		case "auth_basic":
			if len(params) == 1 && strings.Trim(params[0], `"'`) == "Authorization" && d.GetBlock() == nil {
				realm++
				continue
			}
		case "auth_basic_user_file":
			if len(params) == 1 && strings.Trim(params[0], `"'`) == passFile && d.GetBlock() == nil {
				credentials++
				continue
			}
		case "location":
			if managedPathAuthChild(d, server) {
				continue
			}
		}
		return nil, fmt.Errorf("unrecognized %s directive at line %d", d.GetName(), d.GetLine())
	}
	if !managedPathAuthProxy(proxy, server) {
		return nil, fmt.Errorf("unrecognized path authentication proxy directives")
	}
	if realm != 1 || credentials != 1 {
		return nil, fmt.Errorf("expected one managed authentication realm and its matching password file")
	}
	return loc, nil
}

func managedPathAuthChild(d components.IDirective, server *components.Server) bool {
	if d.GetBlock() == nil {
		return false
	}
	if strings.Join(d.GetParameters(), " ") == phpLocationMatch {
		pass := d.GetBlock().FindDirectives("fastcgi_pass")
		if len(pass) != 1 || len(pass[0].GetParameters()) != 1 {
			return false
		}
		if want := findServerPHPLocation(server); want != nil && samePathAuthDirective(d, want) {
			return true
		}
		// A runtime switch may already have replaced or removed the top-level
		// PHP handler. Recognize either stock form of the previously copied handler.
		upstream := pass[0].GetParameters()
		if samePathAuthDirective(d, components.NewPHPProxyDirective(upstream, "")) {
			return true
		}
		for _, param := range d.GetBlock().FindDirectives("fastcgi_param") {
			values := param.GetParameters()
			if len(values) == 2 && values[0] == "SCRIPT_FILENAME" && strings.HasPrefix(values[1], "/www/sites/") && samePathAuthDirective(d, components.NewPHPProxyDirective(upstream, values[1])) {
				return true
			}
		}
		return false
	}
	if samePathAuthDirective(d, newDefaultSensitiveDenyLocation()) {
		return true
	}
	for _, deny := range findServerSensitiveDenyLocations(server) {
		if samePathAuthDirective(d, deny) {
			return true
		}
	}
	return false
}

func samePathAuthDirective(a, b components.IDirective) bool {
	if a.GetName() != b.GetName() {
		return false
	}
	// Generated if conditions may be held as one parameter before serialization
	// and several after parsing. Compare their actual nginx spelling.
	if a.GetName() != "fastcgi_pass" && strings.Join(a.GetParameters(), " ") != strings.Join(b.GetParameters(), " ") {
		return false
	}
	x, y := a.GetBlock(), b.GetBlock()
	if x == nil || y == nil {
		return x == nil && y == nil
	}
	if x.GetCodeBlock() != y.GetCodeBlock() {
		return false
	}
	left, right := x.GetDirectives(), y.GetDirectives()
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if !samePathAuthDirective(left[i], right[i]) {
			return false
		}
	}
	return true
}
