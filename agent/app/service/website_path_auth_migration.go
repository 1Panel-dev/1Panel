package service

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx/components"
	"gorm.io/gorm"
)

func MigrateWebsitePathAuth() error {
	install, err := getAppInstallByKey(constant.AppOpenresty)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	client, err := docker.NewClient()
	if err != nil {
		return err
	}
	defer client.Close()
	containers, err := client.ListContainersByName([]string{install.ContainerName})
	if err != nil {
		return err
	}
	for _, c := range containers {
		if c.State == "running" {
			return migrateWebsitePathAuth(install)
		}
	}
	return fmt.Errorf("OpenResty %s is stopped; path authentication migration is pending", install.ContainerName)
}

func migrateWebsitePathAuth(install model.AppInstall) error {
	websiteListenMutation.Lock()
	defer websiteListenMutation.Unlock()
	websites, err := websiteRepo.GetBy()
	if err != nil {
		return err
	}
	return migrateManagedPathAuthSites(websites, func(action string) error { return opNginx(install.ContainerName, action) })
}

func migrateManagedPathAuthSites(websites []model.Website, operate func(string) error) error {
	var batch []pathAuthFileChange
	var affected []string
	var retry error
	for _, site := range websites {
		if site.Type == constant.Stream {
			continue
		}
		changes, err := planWebsitePathAuthMigration(site)
		if err != nil {
			var fileErr *os.PathError
			if errors.As(err, &fileErr) {
				retry = errors.Join(retry, fmt.Errorf("website %s: %w", site.Alias, err))
			} else {
				global.LOG.Warnf("Website [%s] path authentication needs manual review: %v", site.Alias, err)
			}
			continue
		}
		if len(changes) > 0 {
			affected = append(affected, site.Alias)
			batch = append(batch, changes...)
		}
	}
	err := applyPathAuthFiles(batch, operate)
	if err != nil {
		return errors.Join(retry, fmt.Errorf("websites %v: %w", affected, err))
	}
	if len(affected) > 0 {
		global.LOG.Infof("Migrated website path authentication for %v", affected)
	}
	return retry
}

func planWebsitePathAuthMigration(site model.Website) ([]pathAuthFileChange, error) {
	authDir := GetSitePath(site, SitePathAuthBasicDir)
	info, err := os.Lstat(authDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("expected a regular directory: %s", authDir)
	}
	entries, err := os.ReadDir(authDir)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(entries, func(e os.DirEntry) bool { return strings.HasSuffix(e.Name(), ".conf") }) {
		return nil, nil
	}

	name := GetSitePath(site, SiteConf)
	info, err = os.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("managed authentication directory %s has no active site configuration %s", authDir, name)
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular configuration: %s", name)
	}
	content, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	config, err := parsePathAuthConfig(content)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	server, err := singlePathAuthServer(config)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if !hasPathAuthInclude(server, site.Alias) {
		return nil, fmt.Errorf("%s: active server does not include the managed authentication directory", name)
	}
	if site.Status == constant.WebStopped && !server.HasStopPage() {
		// Older stopped sites deliberately discard their runtime handler and
		// put it back in the start operation, where authorization is reconciled.
		return nil, nil
	}
	oldDirectives := slices.Clone(server.Directives)
	changes, changed, err := prepareWebsitePathAuthBackfill(site, server)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if changed {
		next, err := rewriteManagedAuthInclude(content, oldDirectives, server, site.Alias)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		changes = append(changes, pathAuthFileChange{name, content, next})
	}
	return changes, nil
}

// prepareWebsitePathAuth edits the in-memory server only after all active
// snippets and their credential associations have been recognized.
func prepareWebsitePathAuth(site model.Website, server *components.Server, previous ...*components.Server) ([]pathAuthFileChange, bool, error) {
	owner := server
	if len(previous) > 0 {
		owner = previous[0]
	}
	return prepareWebsitePathAuthMode(site, server, owner, false)
}

func prepareWebsitePathAuthBackfill(site model.Website, server *components.Server) ([]pathAuthFileChange, bool, error) {
	return prepareWebsitePathAuthMode(site, server, server, true)
}

func prepareWebsitePathAuthMode(site model.Website, server, owner *components.Server, backfillOnly bool) ([]pathAuthFileChange, bool, error) {
	if !hasPathAuthInclude(server, site.Alias) {
		return nil, false, nil
	}
	php := findServerPHPLocation(server)
	// The site's existing PHP directive is authoritative. Migration does
	// not select a new backend from the model.
	configs, old, locations, err := collectPathAuthConfigs(files.NewFileOp(), GetSitePath(site, SitePathAuthBasicDir), php != nil, "", server, owner, backfillOnly)
	if err != nil {
		return nil, false, err
	}
	if len(old) == 0 {
		return nil, false, nil
	}
	authLocations := make([]*components.Location, 0, len(locations))
	for _, loc := range locations {
		authLocations = append(authLocations, loc)
	}
	changed, err := ensurePathAuthInclude(server, site.Alias, authLocations...)
	if err != nil {
		return nil, false, err
	}
	changes := make([]pathAuthFileChange, 0, len(configs))
	for _, cfg := range configs {
		changes = append(changes, pathAuthFileChange{cfg.FilePath, old[cfg.FilePath], []byte(nginx.DumpConfig(cfg, nginx.IndentedStyle))})
	}
	return changes, changed, nil
}

// Preserve the rest of the vhost byte-for-byte, including comments, the order
// of custom includes and CRLF. Only move stand-alone panel include lines.
func rewriteManagedAuthInclude(content []byte, before []components.IDirective, after *components.Server, alias string) ([]byte, error) {
	lines := strings.SplitAfter(string(content), "\n")
	remove := make(map[int]bool)
	first := ""
	for _, d := range before {
		if !isPathAuthInclude(d, alias) {
			continue
		}
		line := d.GetLine() - 1
		if line < 0 || line >= len(lines) {
			return nil, fmt.Errorf("cannot locate include on line %d", line+1)
		}
		original := lines[line]
		code, _, _ := strings.Cut(original, "#")
		fields := strings.Fields(strings.TrimSpace(code))
		expected := "/www/sites/" + alias + "/path_auth/*.conf"
		if len(fields) != 2 || fields[0] != "include" || !strings.HasSuffix(fields[1], ";") || strings.Trim(strings.TrimSuffix(fields[1], ";"), "'\"") != expected {
			return nil, fmt.Errorf("cannot isolate the managed include on line %d", line+1)
		}
		if first == "" {
			first = original
		} else if d.GetComment() != "" {
			return nil, fmt.Errorf("duplicate include has a custom comment on line %d", line+1)
		}
		remove[line] = true
	}
	if first == "" {
		return nil, errors.New("missing managed include")
	}
	i := slices.IndexFunc(after.Directives, func(d components.IDirective) bool { return isPathAuthInclude(d, alias) })
	if i < 0 {
		return nil, errors.New("missing reconciled include")
	}
	at := -1
	if i+1 < len(after.Directives) {
		at = after.Directives[i+1].GetLine() - 1
	} else {
		for j := len(lines) - 1; j >= 0; j-- {
			if strings.TrimSpace(lines[j]) == "}" {
				at = j
				break
			}
		}
	}
	if at < 0 || at >= len(lines) {
		return nil, errors.New("cannot locate the include insertion point")
	}
	var buf bytes.Buffer
	for n, line := range lines {
		if n == at {
			buf.WriteString(first)
		}
		if !remove[n] {
			buf.WriteString(line)
		}
	}
	cfg, err := parsePathAuthConfig(buf.Bytes())
	if err != nil {
		return nil, err
	}
	server, err := singlePathAuthServer(cfg)
	if err != nil || !slices.EqualFunc(server.Directives, after.Directives, samePathAuthDirective) {
		return nil, errors.New("custom formatting prevents a lossless reorder")
	}
	return buf.Bytes(), nil
}
