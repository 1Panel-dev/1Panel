package service

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx/components"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx/parser"
)

func readWebsiteInclude(name string) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular configuration file: %s", name)
	}
	return os.ReadFile(name)
}

func prepareWebsiteInclude(name, operation, template string) (websiteFileChange, *components.Config, error) {
	change := websiteFileChange{path: name}
	switch operation {
	case "create":
		for _, file := range []string{name, strings.TrimSuffix(name, ".conf") + ".bak"} {
			if _, err := os.Lstat(file); err == nil {
				return change, nil, buserr.New("ErrNameIsExist")
			} else if !os.IsNotExist(err) {
				return change, nil, err
			}
		}
	case "edit":
		content, err := readWebsiteInclude(name)
		if err != nil {
			return change, nil, err
		}
		change.before = content
		template = string(content)
	default:
		return change, nil, buserr.New("ErrInvalidParams")
	}
	config, err := parser.ParseInclude(template)
	return change, config, err
}

func applyWebsiteInclude(site model.Website, change websiteFileChange, include string, cache bool, commit func() error) (err error) {
	full, err := getNginxFull(&site)
	if err != nil {
		return err
	}
	changes := []websiteFileChange{change}
	if change.before == nil {
		if err := os.MkdirAll(path.Dir(change.path), constant.DirPerm); err != nil {
			return err
		}
	}
	if include != "" {
		cfg := full.SiteConfig
		servers := cfg.Config.FindServers()
		if len(servers) == 0 {
			return errors.New("missing nginx server block")
		}
		servers[0].UpdateDirective("include", []string{include})
		if cache {
			dir := GetSitePath(site, SiteCacheDir)
			if err = os.Mkdir(dir, constant.DirPerm); err == nil {
				defer func() {
					if err != nil {
						if cleanupErr := os.Remove(dir); cleanupErr != nil && !os.IsNotExist(cleanupErr) {
							err = errors.Join(err, cleanupErr)
						}
					}
				}()
			} else if !os.IsExist(err) {
				return err
			} else if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
				return fmt.Errorf("invalid cache directory: %s", dir)
			}
			if len(cfg.Config.FindDirectives("proxy_cache_path")) == 0 {
				cachePath := fmt.Sprintf("/www/sites/%s/cache levels=1:2 keys_zone=proxy_cache_zone_of_%s:5m max_size=1g inactive=24h", site.Alias, site.Alias)
				cfg.Config.UpdateDirective("proxy_cache_path", []string{cachePath})
			}
		}
		changes = append(changes, websiteFileChange{cfg.FilePath, []byte(cfg.OldContent), []byte(nginx.DumpConfig(cfg.Config, nginx.IndentedStyle))})
	}
	return applyWebsiteFiles(changes, func(op string) error { return opNginx(full.Install.ContainerName, op) }, commit, "website")
}

func changeWebsiteInclude(site model.Website, base, operation string) error {
	conf, bak := base+".conf", base+".bak"
	if operation == "delete" {
		var changes []websiteFileChange
		for _, name := range []string{conf, bak} {
			content, err := readWebsiteInclude(name)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if files.IsProtected(name) {
				return buserr.New("ErrPathNotDelete")
			}
			changes = append(changes, websiteFileChange{path: name, before: content})
		}
		if len(changes) == 0 {
			return nil
		}
		full, err := getNginxFull(&site)
		if err != nil {
			return err
		}
		return applyWebsiteFiles(changes, func(op string) error { return opNginx(full.Install.ContainerName, op) }, nil, "website")
	}
	from, to := conf, bak
	if operation == "enable" {
		from, to = to, from
	} else if operation != "disable" {
		return buserr.New("ErrInvalidParams")
	}
	if _, err := os.Lstat(to); err == nil {
		return buserr.New("ErrNameIsExist")
	} else if !os.IsNotExist(err) {
		return err
	}
	if info, err := os.Lstat(from); err != nil {
		return err
	} else if !info.Mode().IsRegular() {
		return fmt.Errorf("not a regular configuration file: %s", from)
	}
	full, err := getNginxFull(&site)
	if err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	operate := func(op string) error { return opNginx(full.Install.ContainerName, op) }
	if err := operate(constant.NginxCheck); err != nil {
		return errors.Join(err, os.Rename(to, from))
	}
	if err := operate(constant.NginxReload); err != nil {
		if restoreErr := os.Rename(to, from); restoreErr != nil {
			return errors.Join(err, restoreErr)
		}
		if checkErr := operate(constant.NginxCheck); checkErr != nil {
			return errors.Join(err, checkErr)
		}
		return errors.Join(err, operate(constant.NginxReload))
	}
	return nil
}
