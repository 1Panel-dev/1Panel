package service

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/utils/nginx/components"
)

func pathAuthProxyDirective(d components.IDirective) bool {
	return d.GetBlock() == nil && (strings.HasPrefix(d.GetName(), "proxy_") || d.GetName() == "chunked_transfer_encoding")
}

func pathAuthUpstream(d components.IDirective) string {
	p := d.GetParameters()
	if len(p) != 1 {
		return ""
	}
	raw := strings.Trim(p[0], `"'`)
	u, err := url.Parse(raw)
	// A URI changes prefix replacement and is illegal in regex locations.
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "$?#\\") || u.Path != "" {
		return ""
	}
	return raw
}

func rootProxyBlock(server *components.Server) components.IBlock {
	if server == nil {
		return nil
	}
	for _, d := range server.Directives {
		p := d.GetParameters()
		if d.GetName() != "location" || len(p) != 1 || strings.Trim(p[0], `"'`) != "/" {
			continue
		}
		if d.GetBlock() != nil && len(d.GetBlock().FindDirectives("proxy_pass")) != 0 {
			return d.GetBlock()
		}
	}
	return nil
}

func pathAuthProxyDirectives(block components.IBlock) ([]components.IDirective, error) {
	if block == nil {
		return nil, nil
	}
	var proxy []components.IDirective
	passes := 0
	for _, d := range block.GetDirectives() {
		if _, ok := d.(*components.Comment); ok {
			continue
		}
		if !pathAuthProxyDirective(d) {
			return nil, fmt.Errorf("cannot inherit %s from root proxy at line %d", d.GetName(), d.GetLine())
		}
		if d.GetName() == "proxy_pass" {
			passes++
			if pathAuthUpstream(d) == "" {
				return nil, fmt.Errorf("path authentication requires a fixed HTTP(S) proxy_pass without a URI at line %d", d.GetLine())
			}
		}
		proxy = append(proxy, d)
	}
	if passes != 1 {
		return nil, fmt.Errorf("expected exactly one root proxy_pass")
	}
	return proxy, nil
}

func managedPathAuthProxy(dirs []components.IDirective, server *components.Server) bool {
	if len(dirs) == 0 {
		return true
	}
	root := rootProxyBlock(server)
	if root == nil {
		return false
	}
	current, err := pathAuthProxyDirectives(root)
	if err == nil && slices.EqualFunc(dirs, current, func(a, b components.IDirective) bool {
		if a.GetName() == "proxy_pass" && b.GetName() == "proxy_pass" {
			old, e := url.Parse(pathAuthUpstream(a))
			next, _ := url.Parse(pathAuthUpstream(b))
			return e == nil && old.Hostname() == next.Hostname() && old.Scheme == next.Scheme
		}
		return samePathAuthDirective(a, b)
	}) {
		return true
	}
	// A port switch can replace the root before its old copies are reconciled.
	pass := dirs[len(dirs)-1]
	target := pathAuthUpstream(pass)
	if pass.GetName() != "proxy_pass" || target == "" {
		return false
	}
	if len(dirs) == 1 {
		u, _ := url.Parse(target)
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		return u.Hostname() == "127.0.0.1" && err == nil && port != 0
	}
	if slices.EqualFunc(dirs, getRootProxyDirectives(target), samePathAuthDirective) {
		return true
	}
	ai := &components.Server{}
	ai.UpdateRootProxyForAi([]string{target})
	return slices.EqualFunc(dirs, ai.Directives[0].GetBlock().GetDirectives(), samePathAuthDirective)
}

func syncPathAuthHandlers(loc *components.Location, server *components.Server, enablePHP bool, proxy string) error {
	dirs, err := pathAuthProxyDirectives(rootProxyBlock(server))
	if err != nil {
		return err
	}
	if len(dirs) > 0 && enablePHP {
		return fmt.Errorf("ambiguous PHP and root proxy handlers")
	}
	loc.Directives = slices.DeleteFunc(loc.Directives, pathAuthProxyDirective)
	if err := syncPathAuthSensitiveDeny(loc, server); err != nil {
		return err
	}
	if err := syncPathAuthLocationPHP(loc, enablePHP, proxy, findServerPHPLocation(server)); err != nil {
		return err
	}
	if len(dirs) > 0 && loc.Modifier == "^~" && loc.Match == "/" {
		// A second prefix for / would collide with the site's root location.
		loc.ChangePath("~*", "^/")
	}
	for _, d := range dirs {
		loc.Directives = append(loc.Directives, &components.Directive{Name: d.GetName(), Parameters: slices.Clone(d.GetParameters())})
	}
	return nil
}
