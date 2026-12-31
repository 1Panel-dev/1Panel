package service

import (
	"errors"
	"fmt"
	"slices"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx/components"
)

func syncAppUpstreams(install model.AppInstall) error {
	sites, err := websiteRepo.GetBy(websiteRepo.WithAppInstallId(install.ID), websiteRepo.WithType(constant.Deployment))
	if err != nil || len(sites) == 0 {
		return err
	}
	next, err := getAppInstallProxyPass(&install)
	if err != nil {
		return err
	}
	for _, site := range sites {
		err = errors.Join(err, syncWebsiteUpstream(site, next))
	}
	return err
}

func syncWebsiteUpstream(site model.Website, next string) error {
	websiteListenMutation.Lock()
	defer websiteListenMutation.Unlock()
	full, err := getNginxFull(&site)
	if err != nil {
		return err
	}
	server, err := singlePathAuthServer(full.SiteConfig.Config)
	if err != nil {
		return err
	}
	commit := func() error {
		result := global.DB.Model(&model.Website{}).Where("id = ? AND proxy = ?", site.ID, site.Proxy).Update("proxy", next)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("website %s changed during proxy update", site.Alias)
		}
		return nil
	}
	if site.Status == constant.WebStopped && !server.HasStopPage() {
		return commit()
	}
	block := rootProxyBlock(server)
	if block == nil {
		return fmt.Errorf("missing root proxy for %s", site.Alias)
	}
	old, target := normalizeProxyPass(site.Proxy), normalizeProxyPass(next)
	pass := block.FindDirectives("proxy_pass")
	if len(pass) != 1 || pathAuthUpstream(pass[0]) != old {
		return fmt.Errorf("unexpected root upstream for %s", site.Alias)
	}
	// The proxy block is mutated in place; validate existing rules against an independent tree.
	original, err := parsePathAuthConfig([]byte(full.SiteConfig.OldContent))
	if err != nil {
		return pathAuthConfigError(err)
	}
	owner, err := singlePathAuthServer(original)
	if err != nil {
		return pathAuthConfigError(err)
	}
	if slices.EqualFunc(block.GetDirectives(), getRootProxyDirectives(old), samePathAuthDirective) {
		server.UpdateRootProxy([]string{target})
	} else {
		block.UpdateDirective("proxy_pass", []string{target})
	}
	return applyWebsiteUpstream(site, full, owner, server, nil, commit)
}

func applyWebsiteUpstream(site model.Website, full dto.NginxFull, owner, server *components.Server, raw []byte, commit func() error) error {
	before := slices.Clone(server.Directives)
	changes, moved, err := prepareWebsitePathAuth(site, server, owner)
	if err != nil {
		return pathAuthConfigError(err)
	}
	if raw == nil {
		raw = []byte(nginx.DumpConfig(full.SiteConfig.Config, nginx.IndentedStyle))
	} else if moved {
		raw, err = rewriteManagedAuthInclude(raw, before, server, site.Alias)
		if err != nil {
			return pathAuthConfigError(err)
		}
	}
	changes = append(changes, pathAuthFileChange{full.SiteConfig.FilePath, []byte(full.SiteConfig.OldContent), raw})
	return applyPathAuthFilesAndCommit(changes, func(op string) error { return opNginx(full.Install.ContainerName, op) }, commit)
}
