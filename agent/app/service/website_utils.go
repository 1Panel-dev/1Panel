package service

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/1Panel-dev/1Panel/agent/utils/xpack"

	"github.com/1Panel-dev/1Panel/agent/app/repo"

	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/i18n"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx/components"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/cmd/server/nginx_conf"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx/parser"
	"github.com/1Panel-dev/1Panel/agent/utils/re"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/client"
	"github.com/pkg/errors"
	"gorm.io/gorm"
)

func handleChineseDomain(domain string) (string, error) {
	if common.ContainsChinese(domain) {
		return common.PunycodeEncode(domain)
	}
	return domain, nil
}

func isHTTPSProxyPass(proxyPass string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(proxyPass)), "https://")
}

func normalizeProxyPass(proxyPass string) string {
	proxyPass = strings.TrimSpace(proxyPass)
	if proxyPass == "" {
		return ""
	}
	if strings.Contains(proxyPass, "://") || strings.HasPrefix(proxyPass, "unix:") {
		return proxyPass
	}
	return fmt.Sprintf("http://%s", proxyPass)
}

func getAppInstallProxyPass(appInstall *model.AppInstall) (string, error) {
	if appInstall == nil {
		return "", errors.New("app install is nil")
	}
	if appInstall.HttpPort > 0 {
		return fmt.Sprintf("http://127.0.0.1:%d", appInstall.HttpPort), nil
	}
	if appInstall.HttpsPort > 0 {
		return fmt.Sprintf("https://127.0.0.1:%d", appInstall.HttpsPort), nil
	}
	return "", fmt.Errorf("app %s has no available http or https port", appInstall.Name)
}

func getAppInstallProxyPassOrEmpty(appInstall *model.AppInstall) string {
	proxyPass, err := getAppInstallProxyPass(appInstall)
	if err != nil {
		return ""
	}
	return proxyPass
}

func hasAppInstallProxyPassChanged(before *model.AppInstall, after *model.AppInstall) bool {
	return getAppInstallProxyPassOrEmpty(before) != getAppInstallProxyPassOrEmpty(after)
}

func getRootProxyDirectives(proxyPass string) []components.IDirective {
	server := &components.Server{}
	server.UpdateRootProxy([]string{normalizeProxyPass(proxyPass)})

	locations := server.FindDirectives("location")
	if len(locations) == 0 || locations[0].GetBlock() == nil {
		return nil
	}

	return append([]components.IDirective(nil), locations[0].GetBlock().GetDirectives()...)
}

func getWebsiteRedirectInclude(website model.Website) string {
	return fmt.Sprintf("/www/sites/%s/redirect/*.conf", website.Alias)
}

func applyLocationProxyPass(location *components.Location, proxyPass string, sni *bool, proxySSLName string) {
	location.UpdateDirective("proxy_pass", []string{proxyPass})

	enableSNI := isHTTPSProxyPass(proxyPass)
	if sni != nil {
		enableSNI = enableSNI && *sni
	}
	if enableSNI {
		location.UpdateDirective("proxy_ssl_server_name", []string{"on"})
	} else {
		location.UpdateDirective("proxy_ssl_server_name", []string{"off"})
	}

	sslName := "$proxy_host"
	if proxySSLName != "" {
		sslName = proxySSLName
	}
	location.UpdateDirective("proxy_ssl_name", []string{sslName})
}

// websiteCreateFiles owns only paths actually created by this attempt.
// Never recursively remove a reused directory (or a newly populated one).
type websiteCreateFiles struct {
	mu         sync.Mutex
	entries    []websiteCreatedPath
	rolledBack bool
	restores   []func() error
}
type websiteCreatedPath struct {
	path string
	info os.FileInfo
}

func (f *websiteCreateFiles) mkdir(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rolledBack {
		return fmt.Errorf("website creation already rolled back")
	}
	return f.mkdirLocked(filepath.Clean(name))
}

func (f *websiteCreateFiles) mkdirLocked(name string) error {
	info, err := os.Lstat(name)
	if err == nil {
		if !info.IsDir() {
			return fmt.Errorf("website path is not a directory: %s", name)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	if err = f.mkdirLocked(filepath.Dir(name)); err != nil {
		return err
	}
	if err = os.Mkdir(name, constant.DirPerm); err != nil {
		if os.IsExist(err) {
			return f.mkdirLocked(name)
		}
		return err
	}
	info, err = os.Lstat(name)
	if err != nil {
		return err
	}
	f.entries = append(f.entries, websiteCreatedPath{name, info})
	return nil
}

// preserveExisting is for user content and logs; generated configuration must
// fail on collision. Exclusive creation also protects against concurrent writes.
func (f *websiteCreateFiles) write(name string, data []byte, mode os.FileMode, preserveExisting bool) error {
	return f.writeReader(name, bytes.NewReader(data), mode, preserveExisting)
}

func (f *websiteCreateFiles) writeReader(name string, data io.Reader, mode os.FileMode, preserveExisting bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rolledBack {
		return fmt.Errorf("website creation already rolled back")
	}
	if err := f.mkdirLocked(filepath.Dir(name)); err != nil {
		return err
	}
	file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if os.IsExist(err) && preserveExisting {
		info, statErr := os.Lstat(name)
		if statErr != nil {
			return statErr
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("website path is not a regular file: %s", name)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("create website file %s: %w", name, err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return err
	}
	f.entries = append(f.entries, websiteCreatedPath{name, info})
	_, err = io.Copy(file, data)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func (f *websiteCreateFiles) rollback() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rolledBack = true
	var firstErr error
	for i := len(f.restores) - 1; i >= 0; i-- {
		if err := f.restores[i](); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	f.restores = nil
	for i := len(f.entries) - 1; i >= 0; i-- {
		entry := f.entries[i]
		info, err := os.Lstat(entry.path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if !os.SameFile(entry.info, info) {
			continue
		}
		// os.Remove refuses non-empty directories, preserving untracked content.
		if err = os.Remove(entry.path); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (f *websiteCreateFiles) copyTemplate(src, dst string) error {
	// Reject symlinks and create files exclusively. The caller rolls back any
	// paths created before a collision or copy error.
	return filepath.Walk(src, func(name string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, name)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return f.mkdir(target)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported template file: %s", name)
		}
		file, err := os.Open(name)
		if err != nil {
			return err
		}
		defer file.Close()
		return f.writeReader(target, file, constant.FilePerm, false)
	})
}

// Only change ownership on files created by this attempt, never recursively on
// an existing document root.
func (f *websiteCreateFiles) chownNew(root string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rolledBack {
		return fmt.Errorf("website creation already rolled back")
	}
	for _, entry := range f.entries {
		rel, err := filepath.Rel(root, entry.path)
		if err != nil {
			return err
		}
		if rel == ".." || filepath.IsAbs(rel) || (len(rel) > 3 && rel[:3] == "../") {
			continue
		}
		info, err := os.Lstat(entry.path)
		if err != nil {
			return err
		}
		if !os.SameFile(entry.info, info) {
			continue
		}
		if err := os.Chown(entry.path, constant.WebsiteUID, constant.WebsiteGID); err != nil {
			return err
		}
	}
	return nil
}

// Serialize sites.json read-modify-write operations across website creations,
// deletions, domain updates, and creation rollbacks.
var wafWebsitesMu sync.Mutex

func updateWAFWebsites(name string, update func([]request.WafWebsite) ([]request.WafWebsite, error)) error {
	wafWebsitesMu.Lock()
	defer wafWebsitesMu.Unlock()
	info, err := os.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("website config is not a regular file: %s", name)
	}
	content, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	var websites []request.WafWebsite
	if len(content) > 0 {
		if err := json.Unmarshal(content, &websites); err != nil {
			return err
		}
	}
	websites, err = update(websites)
	if err != nil {
		return err
	}
	content, err = json.Marshal(websites)
	if err != nil {
		return err
	}
	return os.WriteFile(name, content, info.Mode().Perm())
}

func (f *websiteCreateFiles) addWAFWebsite(name string, website request.WafWebsite) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rolledBack {
		return fmt.Errorf("website creation already rolled back")
	}
	if err := updateWAFWebsites(name, func(websites []request.WafWebsite) ([]request.WafWebsite, error) {
		for _, existing := range websites {
			if existing.Key == website.Key {
				return nil, fmt.Errorf("WAF website already exists: %s", website.Key)
			}
		}
		return append(websites, website), nil
	}); err != nil {
		return err
	}
	f.restores = append(f.restores, func() error {
		return updateWAFWebsites(name, func(websites []request.WafWebsite) ([]request.WafWebsite, error) {
			// Keep the latest records for other sites, including concurrent domain changes.
			remaining := make([]request.WafWebsite, 0, len(websites))
			for _, existing := range websites {
				if existing.Key != website.Key {
					remaining = append(remaining, existing)
				}
			}
			return remaining, nil
		})
	})
	return nil
}

func createIndexFile(website *model.Website, runtime *model.Runtime, created *websiteCreateFiles) error {
	var (
		indexPath      string
		indexContent   string
		websiteService = NewIWebsiteService()
		indexFolder    = GetSitePath(*website, SiteIndexDir)
	)

	switch website.Type {
	case constant.Static:
		if !hasExistingIndexFile(indexFolder, "index.html", "index.htm") {
			indexPath = path.Join(indexFolder, "index.html")
			indexHtml, _ := websiteService.GetDefaultHtml("index")
			indexContent = indexHtml.Content
		}
	case constant.Runtime:
		if runtime.Type == constant.RuntimePHP && !hasExistingIndexFile(indexFolder, "index.php", "index.html", "index.htm") {
			indexPath = path.Join(indexFolder, "index.php")
			indexPhp, _ := websiteService.GetDefaultHtml("php")
			indexContent = indexPhp.Content
		}
	}

	if indexPath != "" {
		if err := created.write(indexPath, []byte(indexContent), constant.FilePerm, true); err != nil {
			return err
		}
	}
	html404, _ := websiteService.GetDefaultHtml("404")
	if err := created.write(path.Join(indexFolder, "404.html"), []byte(html404.Content), constant.FilePerm, true); err != nil {
		return err
	}
	if website.Type == constant.Runtime && runtime.Resource == constant.ResourceAppstore {
		return created.chownNew(indexFolder)
	}

	return nil
}

func hasExistingIndexFile(indexDir string, candidates ...string) bool {
	for _, name := range candidates {
		info, err := os.Stat(path.Join(indexDir, name))
		if err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func createProxyFile(website *model.Website, created *websiteCreateFiles) error {
	proxyFolder := GetSitePath(*website, SiteProxyDir)
	filePath := path.Join(proxyFolder, "root.conf")
	config, err := parser.NewStringParser(string(nginx_conf.Proxy)).Parse()
	if err != nil {
		return err
	}
	config.FilePath = filePath
	directives := config.Directives
	location, ok := directives[0].(*components.Location)
	if !ok {
		return errors.New("error")
	}
	location.ChangePath("^~", "/")
	applyLocationProxyPass(location, website.Proxy, nil, "")
	location.UpdateDirective("proxy_set_header", []string{"Host", "$host"})
	if err := created.write(filePath, []byte(nginx.DumpConfig(config, nginx.IndentedStyle)), constant.FilePerm, false); err != nil {
		return buserr.WithErr("ErrUpdateBuWebsite", err)
	}
	return nil
}

func createWebsiteFolder(website *model.Website, runtime *model.Runtime, created *websiteCreateFiles) error {
	siteFolder := GetSiteDir(website.Alias)
	dirs := []string{siteFolder, path.Join(siteFolder, "log")}
	if website.Type != constant.Stream {
		dirs = append(dirs, path.Join(siteFolder, "index"), path.Join(siteFolder, "ssl"))
	}
	for _, dir := range dirs {
		if err := created.mkdir(dir); err != nil {
			return err
		}
	}
	for _, name := range []string{"access.log", "error.log"} {
		if err := created.write(path.Join(siteFolder, "log", name), nil, constant.FilePerm, true); err != nil {
			return err
		}
	}
	if website.Type == constant.Runtime && runtime.Type == constant.RuntimePHP && runtime.Resource == constant.ResourceLocal {
		if err := created.write(path.Join(siteFolder, "php-pool", "php-fpm.sock"), nil, constant.FilePerm, true); err != nil {
			return err
		}
	}
	if website.Type == constant.Static || (website.Type == constant.Runtime && runtime.Type == constant.RuntimePHP) {
		if err := createIndexFile(website, runtime, created); err != nil {
			return err
		}
	}
	if website.Type == constant.Proxy {
		return createProxyFile(website, created)
	}
	return nil
}

type websiteInitialSSL struct {
	certificate model.WebsiteSSL
	request     request.WebsiteHTTPSOp
}

func configDefaultNginx(website *model.Website, domains []model.WebsiteDomain, appInstall *model.AppInstall, runtime *model.Runtime, streamConfig request.StreamConfig, initialSSL *websiteInitialSSL, created *websiteCreateFiles) error {
	nginxInstall, err := getAppInstallByKey(constant.AppOpenresty)
	if err != nil {
		return err
	}
	if err = createWebsiteFolder(website, runtime, created); err != nil {
		return err
	}
	var (
		configPath string
		config     *components.Config
	)
	if website.Type == constant.Stream {
		if streamConfig.StreamPorts == "" {
			return buserr.New("ErrTypePortRange")
		}
		nginxContent := nginx_conf.GetWebsiteFile("stream_default.conf")
		config, err = parser.NewStringParser(string(nginxContent)).Parse()
		if err != nil {
			return err
		}
		servers := config.FindServers()
		if len(servers) == 0 {
			return errors.New("nginx config is not valid")
		}
		server := servers[0]
		ports := strings.Split(streamConfig.StreamPorts, ",")
		var params []string
		if streamConfig.UDP {
			params = []string{"udp"}
		}
		for _, port := range ports {
			server.UpdateListen(port, false, params...)
			if website.IPV6 {
				server.UpdateListen("[::]:"+port, false, params...)
			}
		}
		siteFolder := path.Join("/www", "sites", website.Alias)
		server.UpdateDirective("access_log", []string{path.Join(siteFolder, "log", "access.log"), "streamlog"})
		server.UpdateDirective("error_log", []string{path.Join(siteFolder, "log", "error.log")})
		server.UpdateDirective("proxy_pass", []string{website.Alias})

		upstream := components.Upstream{
			UpstreamName: website.Alias,
		}
		if streamConfig.Algorithm != "default" {
			upstream.UpdateDirective(streamConfig.Algorithm, []string{})
		}
		upstream.UpstreamServers = parseUpstreamServers(streamConfig.Servers)
		config.Block.Directives = append(config.Block.Directives, &upstream)
		configPath = GetSitePath(*website, StreamConf)
	} else {
		configPath = GetSitePath(*website, SiteConf)
		nginxContent := nginx_conf.GetWebsiteFile("website_default.conf")
		config, err = parser.NewStringParser(string(nginxContent)).Parse()
		if err != nil {
			return err
		}
		servers := config.FindServers()
		if len(servers) == 0 {
			return errors.New("nginx config is not valid")
		}
		server := servers[0]
		server.DeleteListen("80")
		var serverNames []string
		for _, domain := range domains {
			serverNames = append(serverNames, domain.Domain)
			setListen(server, strconv.Itoa(domain.Port), website.IPV6, false, website.DefaultServer, false)
		}
		server.UpdateServerName(serverNames)
		if initialSSL != nil {
			plan := buildWebsiteTLSPlan(domains, nginxInstall.HttpPort, nginxInstall.HttpsPort)
			if err = applyWebsiteSSLConfig(server, *website, plan, initialSSL.request); err != nil {
				return err
			}
			if err = created.write(path.Join(GetSitePath(*website, SiteSSLDir), "fullchain.pem"), []byte(initialSSL.certificate.Pem), constant.FilePerm, false); err != nil {
				return err
			}
			if err = created.write(path.Join(GetSitePath(*website, SiteSSLDir), "privkey.pem"), []byte(initialSSL.certificate.PrivateKey), 0600, false); err != nil {
				return err
			}
		}

		siteFolder := path.Join("/www", "sites", website.Alias)
		server.UpdateDirective("access_log", []string{path.Join(siteFolder, "log", "access.log"), "main"})
		server.UpdateDirective("error_log", []string{path.Join(siteFolder, "log", "error.log")})

		rootIndex := path.Join("/www/sites", website.Alias, "index")
		switch website.Type {
		case constant.Deployment:
			proxy, err := getAppInstallProxyPass(appInstall)
			if err != nil {
				return err
			}
			server.UpdateRootProxy([]string{proxy})
		case constant.Static:
			server.UpdateRoot(rootIndex)
			server.UpdateDirective("error_page", []string{"404", "/404.html"})
		case constant.Proxy:
			nginxInclude := fmt.Sprintf("/www/sites/%s/proxy/*.conf", website.Alias)
			server.UpdateDirective("include", []string{nginxInclude})
			server.UpdateRoot(rootIndex)
		case constant.Runtime:
			switch runtime.Type {
			case constant.RuntimePHP:
				server.UpdateDirective("error_page", []string{"404", "/404.html"})
				if runtime.Resource == constant.ResourceLocal {
					server.UpdateRoot(rootIndex)
					localPath := path.Join(rootIndex, "index.php")
					server.UpdatePHPProxy([]string{website.Proxy}, localPath)
				} else {
					server.UpdateRoot(rootIndex)
					server.UpdatePHPProxy([]string{website.Proxy}, "")
				}
			case constant.RuntimeNode, constant.RuntimeJava, constant.RuntimeGo, constant.RuntimePython, constant.RuntimeDotNet:
				server.UpdateRootProxy([]string{normalizeProxyPass(website.Proxy)})
			}
		case constant.Subsite:
			parentWebsite, err := websiteRepo.GetFirst(repo.WithByID(website.ParentWebsiteID))
			if err != nil {
				return err
			}
			website.Proxy = parentWebsite.Proxy
			rootIndex = path.Join("/www/sites", parentWebsite.Alias, "index", website.SiteDir)
			server.UpdateDirective("error_page", []string{"404", "/404.html"})
			if parentWebsite.Type == constant.Runtime {
				parentRuntime, err := runtimeRepo.GetFirst(context.Background(), repo.WithByID(parentWebsite.RuntimeID))
				if err != nil {
					return err
				}
				website.RuntimeID = parentRuntime.ID
				if parentRuntime.Type == constant.RuntimePHP {
					if parentRuntime.Resource == constant.ResourceLocal {
						server.UpdateRoot(rootIndex)
						localPath := path.Join(rootIndex, "index.php")
						server.UpdatePHPProxy([]string{website.Proxy}, localPath)
					} else {
						server.UpdateRoot(rootIndex)
						server.UpdatePHPProxy([]string{website.Proxy}, "")
					}
				}
			}
			if parentWebsite.Type == constant.Static {
				server.UpdateRoot(rootIndex)
			}
		}
	}
	config.FilePath = configPath
	if err = created.write(configPath, []byte(nginx.DumpConfig(config, nginx.IndentedStyle)), constant.FilePerm, false); err != nil {
		return err
	}
	return nil
}

var defaultWAFRuleNames = []string{"acl", "args", "cookie", "defaultUaBlack", "defaultUrlBlack", "fileExt", "header", "methodWhite", "cdn"}

func moveDefaultWafConfig(websiteDir string, defaultConfigContent []byte, defaultRuleDir string, fileOp files.FileOp) error {
	if !fileOp.Stat(websiteDir) {
		if err := fileOp.CreateDir(websiteDir, constant.DirPerm); err != nil {
			return err
		}
	}
	if err := fileOp.SaveFileWithByte(path.Join(websiteDir, "config.json"), defaultConfigContent, constant.DirPerm); err != nil {
		return err
	}
	websiteRuleDir := path.Join(websiteDir, "rules")
	if !fileOp.Stat(websiteRuleDir) {
		if err := fileOp.CreateDir(websiteRuleDir, constant.DirPerm); err != nil {
			return err
		}
	}
	for _, ruleName := range defaultWAFRuleNames {
		srcPath := path.Join(defaultRuleDir, ruleName+".json")
		if fileOp.Stat(srcPath) {
			_ = fileOp.Copy(srcPath, websiteRuleDir)
		}
	}
	return nil
}

func createAllWebsitesWAFConfig(websites []model.Website) error {
	nginxInstall, err := getAppInstallByKey(constant.AppOpenresty)
	if err != nil {
		return err
	}
	wafDataPath := path.Join(nginxInstall.GetPath(), "1pwaf", "data")
	fileOp := files.NewFileOp()
	if !fileOp.Stat(wafDataPath) {
		return nil
	}
	websitesConfigPath := path.Join(wafDataPath, "conf", "sites.json")
	var websitesArray []request.WafWebsite
	for _, website := range websites {
		wafWebsite := request.WafWebsite{
			Key:     website.Alias,
			Domains: make([]string, 0),
			Host:    make([]string, 0),
		}
		websiteDomains, _ := websiteDomainRepo.GetBy(websiteDomainRepo.WithWebsiteId(website.ID))
		for _, domain := range websiteDomains {
			wafWebsite.Domains = append(wafWebsite.Domains, domain.Domain)
			wafWebsite.Host = append(wafWebsite.Host, domain.Domain+":"+strconv.Itoa(domain.Port))
		}
		websitesArray = append(websitesArray, wafWebsite)
	}
	websitesContent, err := json.Marshal(websitesArray)
	if err != nil {
		return err
	}
	wafWebsitesMu.Lock()
	err = fileOp.SaveFileWithByte(websitesConfigPath, websitesContent, constant.DirPerm)
	wafWebsitesMu.Unlock()
	if err != nil {
		return err
	}
	var (
		defaultConfigPath = path.Join(wafDataPath, "conf", "siteConfig.json")
		defaultRuleDir    = path.Join(wafDataPath, "rules")
		sitesDir          = path.Join(wafDataPath, "sites")
	)
	defaultConfigContent, err := fileOp.GetContent(defaultConfigPath)
	if err != nil {
		return err
	}

	for _, website := range websites {
		websiteDir := path.Join(sitesDir, website.Alias)
		if err := moveDefaultWafConfig(websiteDir, defaultConfigContent, defaultRuleDir, fileOp); err != nil {
			return err
		}
	}
	return nil
}

func createOpenBasedirConfig(website *model.Website) {
	fileOp := files.NewFileOp()
	userIniPath := path.Join(GetSitePath(*website, SiteIndexDir), ".user.ini")
	_ = fileOp.CreateFile(userIniPath)
	_ = fileOp.SaveFile(userIniPath, fmt.Sprintf("open_basedir=/www/sites/%s/index:/tmp/", website.Alias), 0644)
}

func createWafConfig(website *model.Website, domains []model.WebsiteDomain, created *websiteCreateFiles) error {
	nginxInstall, err := getAppInstallByKey(constant.AppOpenresty)
	if err != nil {
		return err
	}
	wafDataPath := path.Join(nginxInstall.GetPath(), "1pwaf", "data")
	fileOp := files.NewFileOp()
	if !fileOp.Stat(wafDataPath) {
		return nil
	}
	websitesConfigPath := path.Join(wafDataPath, "conf", "sites.json")
	wafWebsite := request.WafWebsite{
		Key:     website.Alias,
		Domains: make([]string, 0),
		Host:    make([]string, 0),
	}

	for _, domain := range domains {
		wafWebsite.Domains = append(wafWebsite.Domains, domain.Domain)
		wafWebsite.Host = append(wafWebsite.Host, domain.Domain+":"+strconv.Itoa(domain.Port))
	}

	var (
		sitesDir          = path.Join(wafDataPath, "sites")
		defaultConfigPath = path.Join(wafDataPath, "conf", "siteConfig.json")
		defaultRuleDir    = path.Join(wafDataPath, "rules")
		websiteDir        = path.Join(sitesDir, website.Alias)
	)

	defaultConfigContent, err := fileOp.GetContent(defaultConfigPath)
	if err != nil {
		return err
	}

	if err := created.write(path.Join(websiteDir, "config.json"), defaultConfigContent, constant.FilePerm, false); err != nil {
		return err
	}
	if err := created.mkdir(path.Join(websiteDir, "rules")); err != nil {
		return err
	}
	for _, name := range defaultWAFRuleNames {
		data, err := os.ReadFile(path.Join(defaultRuleDir, name+".json"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if err := created.write(path.Join(websiteDir, "rules", name+".json"), data, constant.FilePerm, false); err != nil {
			return err
		}
	}
	if err := created.addWAFWebsite(websitesConfigPath, wafWebsite); err != nil {
		return err
	}

	return nil
}

func delNginxConfig(website model.Website, force bool) error {
	fileOp := files.NewFileOp()
	var (
		configPath string
	)
	if website.Type == constant.Stream {
		configPath = GetSitePath(website, StreamConf)

	} else {
		configPath = GetSitePath(website, SiteConf)
	}
	if fileOp.Stat(configPath) {
		if err := fileOp.DeleteFile(configPath); err != nil {
			return err
		}
	}
	sitePath := GetSiteDir(website.Alias)
	if fileOp.Stat(sitePath) {
		xpack.MultiNodeProvider.RemoveTamper(website.Alias)
		_ = fileOp.DeleteDir(sitePath)
	}

	nginxApp, err := appRepo.GetFirst(appRepo.WithKey(constant.AppOpenresty))
	if err != nil {
		return err
	}
	nginxInstall, err := appInstallRepo.GetFirst(appInstallRepo.WithAppId(nginxApp.ID))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if err := opNginx(nginxInstall.ContainerName, constant.NginxReload); err != nil {
		if force {
			return nil
		}
		return err
	}
	return nil
}

func delWafConfig(website model.Website, force bool) error {
	nginxInstall, err := getAppInstallByKey(constant.AppOpenresty)
	if err != nil {
		return err
	}
	if !common.CompareVersion(nginxInstall.Version, "1.21.4.3-2-0") {
		return nil
	}
	wafDataPath := path.Join(nginxInstall.GetPath(), "1pwaf", "data")
	fileOp := files.NewFileOp()
	if !fileOp.Stat(wafDataPath) {
		return nil
	}
	websitesConfigPath := path.Join(wafDataPath, "conf", "sites.json")
	if err := updateWAFWebsites(websitesConfigPath, func(websites []request.WafWebsite) ([]request.WafWebsite, error) {
		remaining := make([]request.WafWebsite, 0, len(websites))
		for _, existing := range websites {
			if existing.Key != website.Alias {
				remaining = append(remaining, existing)
			}
		}
		return remaining, nil
	}); err != nil {
		return err
	}

	for _, websiteDataDir := range []string{
		path.Join(wafDataPath, "sites", website.Alias),
		path.Join(wafDataPath, "db", "monitor", website.Alias),
		path.Join(wafDataPath, "db", "sites", website.Alias),
	} {
		_ = fileOp.DeleteDir(websiteDataDir)
	}

	if err := opNginx(nginxInstall.ContainerName, constant.NginxReload); err != nil {
		if force {
			return nil
		}
		return err
	}
	return nil
}

func isHttp3(server *components.Server) bool {
	for _, listen := range server.Listens {
		for _, param := range listen.Parameters {
			if param == "quic" {
				return true
			}
		}
	}
	return false
}

func addListenAndServerName(website model.Website, domains []model.WebsiteDomain) error {
	nginxFull, err := getNginxFull(&website)
	if err != nil {
		return nil
	}
	nginxConfig := nginxFull.SiteConfig
	config := nginxFull.SiteConfig.Config
	server := config.FindServers()[0]
	http3 := isHttp3(server)

	var allDomains []string
	existDomains, _ := websiteDomainRepo.GetBy(websiteDomainRepo.WithWebsiteId(website.ID))
	for _, domain := range existDomains {
		allDomains = append(allDomains, domain.Domain)
	}

	for _, domain := range domains {
		setListen(server, strconv.Itoa(domain.Port), website.IPV6, http3, website.DefaultServer, website.Protocol == constant.ProtocolHTTPS && domain.SSL)
		allDomains = append(allDomains, domain.Domain)
	}
	server.UpdateServerName(allDomains)

	if err = nginx.WriteConfig(config, nginx.IndentedStyle); err != nil {
		return err
	}
	return nginxCheckAndReload(nginxConfig.OldContent, nginxConfig.FilePath, nginxFull.Install.ContainerName)
}

func deleteListenAndServerName(website model.Website, binds []string, domains []string) error {
	nginxFull, err := getNginxFull(&website)
	if err != nil {
		return nil
	}
	nginxConfig := nginxFull.SiteConfig
	config := nginxFull.SiteConfig.Config
	server := config.FindServers()[0]
	for _, bind := range binds {
		server.DeleteListen(bind)
		server.DeleteListen("[::]:" + bind)
	}
	for _, domain := range domains {
		server.DeleteServerName(domain)
	}

	if err := nginx.WriteConfig(config, nginx.IndentedStyle); err != nil {
		return err
	}
	return nginxCheckAndReload(nginxConfig.OldContent, nginxConfig.FilePath, nginxFull.Install.ContainerName)
}

func setListen(server *components.Server, port string, ipv6, http3, defaultServer, ssl bool) {
	var params []string
	if ssl {
		params = []string{"ssl"}
	}
	server.UpdateListen(port, defaultServer, params...)
	if ssl && http3 {
		server.UpdateListen(port, defaultServer, "quic")
	}
	if !ipv6 {
		return
	}
	server.UpdateListen("[::]:"+port, defaultServer, params...)
	if ssl && http3 {
		server.UpdateListen("[::]:"+port, defaultServer, "quic")
	}
}

func disableWebsiteSSL(website model.Website) error {
	nginxFull, err := getNginxFull(&website)
	if err != nil {
		return err
	}
	site := nginxFull.SiteConfig
	servers := site.Config.FindServers()
	if len(servers) == 0 {
		return errors.New("nginx config is not valid")
	}
	server := servers[0]
	// A reinstall can change both default ports without changing this site's listeners.
	server.Listens = slices.DeleteFunc(server.Listens, func(l *components.ServerListen) bool {
		return slices.Contains(l.Parameters, "ssl") || slices.Contains(l.Parameters, "quic") || slices.Contains(l.Parameters, "http3")
	})
	binds := make(map[string]bool)
	for _, listen := range server.Listens {
		bind := listen.Bind
		// Don't widen an address-specific HTTP listener to a wildcard.
		if host, port, err := net.SplitHostPort(bind); err == nil {
			bind = port
			if strings.Contains(host, ":") {
				bind = "[::]:" + port
			}
		}
		binds[bind] = true
	}
	addHTTP := func(bind string) {
		if !binds[bind] {
			server.AddListen(bind, website.DefaultServer)
			binds[bind] = true
		}
	}
	for _, domain := range website.Domains {
		if domain.Port <= 0 {
			continue
		}
		port := strconv.Itoa(domain.Port)
		addHTTP(port)
		if website.IPV6 {
			addHTTP("[::]:" + port)
		}
	}
	if len(server.Listens) == 0 {
		return errors.New("no HTTP listener available for website")
	}

	wasStopped := server.HasStopPage()
	server.RemoveHTTP2HTTPS()
	for _, param := range getNginxParamsFromStaticFile(dto.SSL, nil) {
		if strings.HasPrefix(param.Name, "ssl_") {
			server.RemoveDirective(param.Name, nil)
		}
	}
	server.RemoveDirective("ssl", nil)
	server.RemoveDirective("http2", nil)
	server.RemoveDirective("http3", nil)
	server.RemoveDirective("add_header", []string{"Strict-Transport-Security"})
	server.Directives = slices.DeleteFunc(server.Directives, func(dir components.IDirective) bool {
		params := dir.GetParameters()
		switch dir.GetName() {
		case "proxy_set_header":
			return slices.Equal(params, []string{"X-Forwarded-Proto", "https"})
		case "add_header":
			return len(params) >= 2 && params[0] == "Alt-Svc" && strings.HasPrefix(strings.Trim(params[1], "\"'"), "h3=")
		}
		return false
	})
	if wasStopped {
		server.EnableStopPage()
	}
	if err := nginx.WriteConfig(site.Config, nginx.IndentedStyle); err != nil {
		return err
	}
	return nginxCheckAndReload(site.OldContent, site.FilePath, nginxFull.Install.ContainerName)
}

func createPemFile(website model.Website, websiteSSL model.WebsiteSSL) error {
	configDir := GetSitePath(website, SiteSSLDir)
	fileOp := files.NewFileOp()

	if !fileOp.Stat(configDir) {
		if err := fileOp.CreateDir(configDir, constant.DirPerm); err != nil {
			return err
		}
	}

	fullChainFile := path.Join(configDir, "fullchain.pem")
	privatePemFile := path.Join(configDir, "privkey.pem")

	if !fileOp.Stat(fullChainFile) {
		if err := fileOp.CreateFile(fullChainFile); err != nil {
			return err
		}
	}
	if !fileOp.Stat(privatePemFile) {
		if err := fileOp.CreateFile(privatePemFile); err != nil {
			return err
		}
	}

	if err := fileOp.WriteFile(fullChainFile, strings.NewReader(websiteSSL.Pem), constant.DirPerm); err != nil {
		return err
	}
	if err := fileOp.WriteFile(privatePemFile, strings.NewReader(websiteSSL.PrivateKey), constant.DirPerm); err != nil {
		return err
	}
	return nil
}

type websiteTLSPlan struct {
	httpPorts       []int
	httpsPorts      []int
	redirectPort    int
	defaultHTTPPort int
	hasDefaultHTTP  bool
}

func buildWebsiteTLSPlan(domains []model.WebsiteDomain, defaultHTTPPort, defaultHTTPSPort int) websiteTLSPlan {
	httpPorts := make(map[int]struct{})
	httpsPorts := make(map[int]struct{})
	plan := websiteTLSPlan{defaultHTTPPort: defaultHTTPPort}

	for _, domain := range domains {
		if domain.Port == defaultHTTPPort {
			plan.hasDefaultHTTP = true
		}
		if domain.SSL {
			httpsPorts[domain.Port] = struct{}{}
		} else {
			httpPorts[domain.Port] = struct{}{}
		}
	}
	if plan.hasDefaultHTTP {
		httpsPorts[defaultHTTPSPort] = struct{}{}
	}
	if len(httpsPorts) == 0 {
		for port := range httpPorts {
			httpsPorts[port] = struct{}{}
		}
	}
	for port := range httpsPorts {
		delete(httpPorts, port)
	}
	for port := range httpPorts {
		plan.httpPorts = append(plan.httpPorts, port)
	}
	for port := range httpsPorts {
		plan.httpsPorts = append(plan.httpsPorts, port)
	}
	sort.Ints(plan.httpPorts)
	sort.Ints(plan.httpsPorts)
	if plan.hasDefaultHTTP {
		plan.redirectPort = defaultHTTPSPort
	} else if len(plan.httpsPorts) > 0 {
		plan.redirectPort = plan.httpsPorts[0]
	}
	return plan
}

func getHttpsPort(websiteID uint) map[int]struct{} {
	domains, err := websiteDomainRepo.GetBy(websiteDomainRepo.WithWebsiteId(websiteID))
	if err != nil {
		return nil
	}
	nginxInstall, _ := getAppInstallByKey(constant.AppOpenresty)
	plan := buildWebsiteTLSPlan(domains, nginxInstall.HttpPort, nginxInstall.HttpsPort)
	httpsPorts := make(map[int]struct{}, len(plan.httpsPorts))
	for _, port := range plan.httpsPorts {
		httpsPorts[port] = struct{}{}
	}
	return httpsPorts
}

func getHTTPSRedirectCustomPort() bool {
	value, err := settingRepo.GetValueByKey(constant.HTTPSRedirectCustomPortKey)
	return err != nil || value != constant.StatusDisable
}

func effectiveHTTPSRedirectPort(useCustomPort bool, httpsPort int) int {
	if useCustomPort && httpsPort > 0 {
		return httpsPort
	}
	return 443
}

func getGlobalHTTPSRedirectPort() (int, error) {
	appInstall, err := getAppInstallByKey(constant.AppOpenresty)
	if err != nil {
		return 0, err
	}
	return effectiveHTTPSRedirectPort(getHTTPSRedirectCustomPort(), appInstall.HttpsPort), nil
}

func getWebsiteHTTPSRedirectState(website model.Website) (components.HTTPToHTTPSRedirectState, error) {
	filePath := GetWebsiteConfigPath(website)
	content, err := os.ReadFile(filePath)
	if os.IsNotExist(err) {
		return components.HTTPToHTTPSRedirectState{}, nil
	}
	if err != nil {
		return components.HTTPToHTTPSRedirectState{}, err
	}
	config, err := parser.NewStringParser(string(content)).Parse()
	if err != nil {
		return components.HTTPToHTTPSRedirectState{}, err
	}
	servers := config.FindServers()
	if len(servers) == 0 {
		return components.HTTPToHTTPSRedirectState{}, nil
	}
	return servers[0].HTTPToHTTPSRedirectState(), nil
}

func resolveWebsiteHTTPSRedirectPort(server *components.Server, req request.WebsiteHTTPSOp) (int, bool, error) {
	if req.HttpConfig != constant.HTTPToHTTPS {
		return 0, false, nil
	}
	state := server.HTTPToHTTPSRedirectState()
	if state.HasUnmanaged {
		return 0, false, nil
	}
	if req.HTTPSRedirectPort != nil {
		return *req.HTTPSRedirectPort, true, nil
	}
	port, err := getGlobalHTTPSRedirectPort()
	if err != nil {
		return 0, false, err
	}
	return port, true, nil
}

func buildWebsiteSSLParams(alias string, req request.WebsiteHTTPSOp, redirectPort int) []dto.NginxParam {
	nginxParams := getNginxParamsFromStaticFile(dto.SSL, []dto.NginxParam{})
	if redirectPort == 0 {
		filtered := make([]dto.NginxParam, 0, len(nginxParams))
		for _, param := range nginxParams {
			if param.Name == "error_page" && len(param.Params) > 0 && param.Params[0] == "497" {
				continue
			}
			filtered = append(filtered, param)
		}
		nginxParams = filtered
	}
	for i := range nginxParams {
		switch nginxParams[i].Name {
		case "ssl_certificate":
			nginxParams[i].Params = []string{path.Join("/www", "sites", alias, "ssl", "fullchain.pem")}
		case "ssl_certificate_key":
			nginxParams[i].Params = []string{path.Join("/www", "sites", alias, "ssl", "privkey.pem")}
		case "ssl_protocols":
			nginxParams[i].Params = req.SSLProtocol
			if len(req.SSLProtocol) == 0 {
				nginxParams[i].Params = []string{"TLSv1.3", "TLSv1.2"}
			}
		case "ssl_ciphers":
			nginxParams[i].Params = []string{req.Algorithm}
			if len(req.Algorithm) == 0 {
				nginxParams[i].Params = []string{"ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305:ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:DHE-RSA-AES256-GCM-SHA384:DHE-RSA-AES128-GCM-SHA256:ECDHE-RSA-AES256-SHA384:ECDHE-RSA-AES128-SHA256:!aNULL:!eNULL:!EXPORT:!DSS:!DES:!RC4:!3DES:!MD5:!PSK:!KRB5:!SRP:!CAMELLIA:!SEED"}
			}
		case "error_page":
			if len(nginxParams[i].Params) >= 2 && nginxParams[i].Params[0] == "497" {
				nginxParams[i].Params[1] = components.HTTPSRedirectTarget(redirectPort)
			}
		}
	}
	if req.Hsts {
		hstsValue := "\"max-age=31536000\""
		if req.HstsIncludeSubDomains {
			hstsValue = "\"max-age=31536000; includeSubDomains\""
		}
		nginxParams = append(nginxParams, dto.NginxParam{
			Name:   "add_header",
			Params: []string{"Strict-Transport-Security", hstsValue},
		})
	}
	if req.Http3 {
		nginxParams = append(nginxParams, dto.NginxParam{
			Name:   "add_header",
			Params: []string{"Alt-Svc", "'h3=\":443\"; ma=2592000'"},
		})
	}
	return nginxParams
}

func applyWebsiteSSLConfig(server *components.Server, website model.Website, plan websiteTLSPlan, req request.WebsiteHTTPSOp) error {
	redirectPort, applyRedirect, err := resolveWebsiteHTTPSRedirectPort(server, req)
	if err != nil {
		return err
	}
	if server.HasStopPage() {
		defer server.EnableStopPage()
	}
	for _, port := range plan.httpsPorts {
		portStr := strconv.Itoa(port)
		server.RemoveListenByBind(portStr)
		server.RemoveListenByBind("[::]:" + portStr)
		setListen(server, portStr, website.IPV6, req.Http3, website.DefaultServer, true)
	}
	server.UpdateDirective("http2", []string{"on"})

	defaultHTTPPort := strconv.Itoa(plan.defaultHTTPPort)
	switch req.HttpConfig {
	case constant.HTTPSOnly:
		if plan.hasDefaultHTTP {
			server.RemoveListenByBind(defaultHTTPPort)
			server.RemoveListenByBind("[::]:" + defaultHTTPPort)
		}
		server.RemoveDirective("if", []string{"($scheme"})
	case constant.HTTPToHTTPS:
		if plan.hasDefaultHTTP {
			setListen(server, defaultHTTPPort, website.IPV6, false, website.DefaultServer, false)
		}
		if applyRedirect {
			server.AddHTTP2HTTPS(redirectPort)
		}
	case constant.HTTPAlso:
		if plan.hasDefaultHTTP {
			setListen(server, defaultHTTPPort, website.IPV6, false, website.DefaultServer, false)
		}
		server.RemoveDirective("if", []string{"($scheme"})
	}

	if !req.Hsts {
		server.RemoveDirective("add_header", []string{"Strict-Transport-Security", "\"max-age=31536000\""})
		server.RemoveDirective("add_header", []string{"Strict-Transport-Security", "\"max-age=31536000; includeSubDomains\""})
	}
	if !req.Http3 {
		for _, port := range plan.httpsPorts {
			server.RemoveListen(strconv.Itoa(port), "quic")
			if website.IPV6 {
				server.RemoveListen("[::]:"+strconv.Itoa(port), "quic")
			}
		}
		server.RemoveDirective("add_header", []string{"Alt-Svc"})
	}

	if !applyRedirect {
		redirectPort = 0
	}
	for _, param := range buildWebsiteSSLParams(website.Alias, req, redirectPort) {
		server.UpdateDirective(param.Name, param.Params)
	}
	return nil
}

func applySSL(website *model.Website, websiteSSL model.WebsiteSSL, req request.WebsiteHTTPSOp) error {
	nginxFull, err := getNginxFull(website)
	if err != nil {
		return nil
	}
	domains, err := websiteDomainRepo.GetBy(websiteDomainRepo.WithWebsiteId(website.ID))
	if err != nil {
		return nil
	}
	config := nginxFull.SiteConfig.Config
	servers := config.FindServers()
	if len(servers) == 0 {
		return nil
	}
	server := servers[0]
	plan := buildWebsiteTLSPlan(domains, nginxFull.Install.HttpPort, nginxFull.Install.HttpsPort)
	if err = applyWebsiteSSLConfig(server, *website, plan, req); err != nil {
		return err
	}

	if err = createPemFile(*website, websiteSSL); err != nil {
		return err
	}
	if err = nginx.WriteConfig(config, nginx.IndentedStyle); err != nil {
		return err
	}
	return nginxCheckAndReload(nginxFull.SiteConfig.OldContent, nginxFull.SiteConfig.FilePath, nginxFull.Install.ContainerName)
}

func getParamArray(key string, param interface{}) []string {
	var res []string
	switch p := param.(type) {
	case string:
		if key == "index" {
			res = strings.Split(p, "\n")
			return res
		}

		res = strings.Split(p, " ")
		return res
	}
	return res
}

func handleParamMap(paramMap map[string]string, keys []string) []dto.NginxParam {
	var nginxParams []dto.NginxParam
	for k, v := range paramMap {
		for _, name := range keys {
			if name == k {
				param := dto.NginxParam{
					Name:   k,
					Params: getParamArray(k, v),
				}
				nginxParams = append(nginxParams, param)
			}
		}
	}
	return nginxParams
}

func getNginxParams(params interface{}, keys []string) []dto.NginxParam {
	var nginxParams []dto.NginxParam

	switch p := params.(type) {
	case map[string]interface{}:
		return handleParamMap(toMapStr(p), keys)
	case []interface{}:
		for _, mA := range p {
			if m, ok := mA.(map[string]interface{}); ok {
				nginxParams = append(nginxParams, handleParamMap(toMapStr(m), keys)...)
			}
		}
	}
	return nginxParams
}

func toMapStr(m map[string]interface{}) map[string]string {
	ret := make(map[string]string, len(m))
	for k, v := range m {
		ret[k] = fmt.Sprint(v)
	}
	return ret
}

func deleteWebsiteFolder(website *model.Website) error {
	siteFolder := GetSitePath(*website, SiteDir)
	fileOp := files.NewFileOp()
	if fileOp.Stat(siteFolder) {
		_ = fileOp.DeleteDir(siteFolder)
	}
	if website.Type == constant.Stream {
		steamFilePath := GetSitePath(*website, StreamConf)
		if fileOp.Stat(steamFilePath) {
			_ = fileOp.DeleteFile(steamFilePath)
		}
	} else {
		nginxFilePath := GetSitePath(*website, SiteConf)
		if fileOp.Stat(nginxFilePath) {
			_ = fileOp.DeleteFile(nginxFilePath)
		}
	}
	return nil
}

func opWebsite(website *model.Website, operate string) error {
	return opWebsiteContext(context.Background(), website, operate)
}

func opWebsiteContext(ctx context.Context, website *model.Website, operate string) error {
	websiteListenMutation.Lock()
	defer websiteListenMutation.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	nginxInstall, err := getNginxFull(website)
	if err != nil {
		return err
	}
	config := nginxInstall.SiteConfig.Config
	servers := config.FindServers()
	if len(servers) == 0 {
		return errors.New("nginx config is not valid")
	}
	server := servers[0]
	before := nginx.DumpConfig(config, nginx.IndentedStyle)
	var authChanges []pathAuthFileChange
	if operate == constant.StopWeb {
		changed := false
		for _, siteServer := range servers {
			if siteServer.EnableStopPage() {
				changed = true
			}
		}
		website.Status = constant.WebStopped
		if !changed {
			return nil
		}
	}
	if operate == constant.StartWeb {
		for _, siteServer := range servers {
			siteServer.DisableStopPage()
		}
		// Older agents stopped sites by replacing the root and deleting routes.
		for _, directive := range server.Directives {
			if directive.GetName() == "root" && slices.Equal(directive.GetParameters(), []string{components.StopPageRoot}) {
				if hasPathAuthInclude(server, website.Alias) {
					if _, err := singlePathAuthServer(config); err != nil {
						return pathAuthConfigError(fmt.Errorf("%s: %w", config.FilePath, err))
					}
				}
				if err := restoreLegacyWebsiteRoutes(server, website); err != nil {
					return err
				}
				// The legacy stop page removed the PHP handler. Its directory rules
				// can only be synchronized once the original handler is available.
				authChanges, _, err = prepareWebsitePathAuth(*website, server)
				if err != nil {
					return pathAuthConfigError(err)
				}
				break
			}
		}
		website.Status = constant.WebRunning
		now := time.Now()
		if website.ExpireDate.Before(now) {
			defaultDate, _ := time.Parse(constant.DateLayout, constant.WebsiteDefaultExpireDate)
			website.ExpireDate = defaultDate
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	after := nginx.DumpConfig(config, nginx.IndentedStyle)
	if len(authChanges) > 0 {
		authChanges = append(authChanges, pathAuthFileChange{
			path: config.FilePath, before: []byte(nginxInstall.SiteConfig.OldContent), after: []byte(after),
		})
		// Finish the reload or rollback once a multi-file update has begun.
		return applyPathAuthFiles(authChanges, func(action string) error {
			return opNginx(nginxInstall.Install.ContainerName, action)
		})
	}
	if before == after {
		return nil
	}
	if err := nginx.WriteConfig(config, nginx.IndentedStyle); err != nil {
		return err
	}
	return nginxCheckAndReloadContext(ctx, nginxInstall.SiteConfig.OldContent, config.FilePath, nginxInstall.Install.ContainerName)
}

func restoreLegacyWebsiteRoutes(server *components.Server, website *model.Website) error {
	absoluteIncludeDir := GetSitePath(*website, SiteProxyDir)
	fileOp := files.NewFileOp()
	if fileOp.Stat(absoluteIncludeDir) && !files.IsEmptyDir(absoluteIncludeDir) {
		proxyInclude := fmt.Sprintf("/www/sites/%s/proxy/*.conf", website.Alias)
		server.UpdateDirective("include", []string{proxyInclude})
	}
	rewriteInclude := fmt.Sprintf("/www/sites/%s/rewrite/%s.conf", website.Alias, website.Alias)
	absoluteRewritePath := GetSitePath(*website, SiteReWritePath)
	if fileOp.Stat(absoluteRewritePath) {
		server.UpdateDirective("include", []string{rewriteInclude})
	}
	redirectInclude := getWebsiteRedirectInclude(*website)
	absoluteRedirectPath := GetSitePath(*website, SiteRedirectDir)
	if fileOp.Stat(absoluteRedirectPath) {
		server.UpdateDirective("include", []string{redirectInclude})
	}
	rootIndex := path.Join("/www/sites", website.Alias, "index")
	if website.SiteDir != "/" {
		rootIndex = path.Join(rootIndex, website.SiteDir)
	}
	switch website.Type {
	case constant.Deployment:
		server.RemoveDirective("root", nil)
		appInstall, err := appInstallRepo.GetFirst(repo.WithByID(website.AppInstallID))
		if err != nil {
			return err
		}
		proxy, err := getAppInstallProxyPass(&appInstall)
		if err != nil {
			return err
		}
		server.UpdateRootProxy([]string{proxy})
	case constant.Static:
		server.UpdateRoot(rootIndex)
		server.UpdateRootLocation()
	case constant.Proxy:
		server.RemoveDirective("root", nil)
	case constant.Runtime:
		server.UpdateRoot(rootIndex)
		localPath := ""
		runtime, err := runtimeRepo.GetFirst(context.Background(), repo.WithByID(website.RuntimeID))
		if err != nil {
			return err
		}
		if runtime.Type == constant.RuntimePHP {
			if website.ProxyType == constant.RuntimeProxyUnix || website.ProxyType == constant.RuntimeProxyTcp {
				localPath = path.Join(rootIndex, "index.php")
			}
			server.UpdatePHPProxy([]string{website.Proxy}, localPath)
		} else {
			proxy := normalizeProxyPass(website.Proxy)
			server.UpdateRootProxy([]string{proxy})
		}
	case constant.Subsite:
		parentWebsite, err := websiteRepo.GetFirst(repo.WithByID(website.ParentWebsiteID))
		if err != nil {
			return err
		}
		website.Proxy = parentWebsite.Proxy
		rootIndex = path.Join("/www/sites", parentWebsite.Alias, "index", website.SiteDir)
		if parentWebsite.Type == constant.Runtime {
			parentRuntime, err := runtimeRepo.GetFirst(context.Background(), repo.WithByID(parentWebsite.RuntimeID))
			if err != nil {
				return err
			}
			website.RuntimeID = parentRuntime.ID
			if parentRuntime.Type == constant.RuntimePHP {
				server.UpdateRoot(rootIndex)
				localPath := ""
				if parentRuntime.Resource == constant.ResourceLocal {
					localPath = path.Join(rootIndex, "index.php")
				}
				server.UpdatePHPProxy([]string{website.Proxy}, localPath)
			}
		}
		if parentWebsite.Type == constant.Static {
			server.UpdateRoot(rootIndex)
		}
	}
	return nil
}

func changeIPV6(website model.Website, enable bool) error {
	nginxFull, err := getNginxFull(&website)
	if err != nil {
		return nil
	}
	config := nginxFull.SiteConfig.Config
	server := config.FindServers()[0]
	listens := server.Listens
	if enable {
		for _, listen := range listens {
			if strings.HasPrefix(listen.Bind, "[::]:") {
				continue
			}
			exist := false
			ipv6Bind := fmt.Sprintf("[::]:%s", listen.Bind)
			for _, li := range listens {
				if li.Bind == ipv6Bind {
					exist = true
					break
				}
			}
			if !exist {
				server.UpdateListen(ipv6Bind, false, listen.GetParameters()[1:]...)
			}
		}
	} else {
		for _, listen := range listens {
			if strings.HasPrefix(listen.Bind, "[::]:") {
				server.RemoveListenByBind(listen.Bind)
			}
		}
	}
	if err := nginx.WriteConfig(config, nginx.IndentedStyle); err != nil {
		return err
	}
	return nginxCheckAndReload(nginxFull.SiteConfig.OldContent, config.FilePath, nginxFull.Install.ContainerName)
}

func checkIsLinkApp(website model.Website) bool {
	if website.Type == constant.Deployment {
		return true
	}
	if website.Type == constant.Runtime {
		runtime, _ := runtimeRepo.GetFirst(context.Background(), repo.WithByID(website.RuntimeID))
		return runtime.Resource == constant.ResourceAppstore
	}
	return false
}

func chownRootDir(path string) error {
	cmdMgr := cmd.NewCommandMgr(cmd.WithTimeout(1 * time.Second))
	owner := fmt.Sprintf("%d:%d", constant.WebsiteUID, constant.WebsiteGID)
	if err := cmdMgr.Run("chown", "-R", owner, path); err != nil {
		return err
	}
	return nil
}

func getWebsiteDomains(domains []request.WebsiteDomain, defaultHTTPPort, defaultHTTPsPort int, websiteID uint) (domainModels []model.WebsiteDomain, addPorts []int, addDomains []string, err error) {
	var (
		ports     = make(map[int]struct{})
		existPort = make(map[int]struct{})
	)
	existDomains, _ := websiteDomainRepo.GetBy(websiteDomainRepo.WithWebsiteId(websiteID))
	for _, domain := range existDomains {
		existPort[domain.Port] = struct{}{}
	}
	for _, domain := range domains {
		if domain.Domain == "" {
			continue
		}
		if !(common.IsValidNginxServerName(domain.Domain) || common.IsValidIP(domain.Domain)) {
			err = buserr.WithName("ErrDomainFormat", domain.Domain)
			return
		}
		var domainModel model.WebsiteDomain
		domainModel.Domain, err = handleChineseDomain(domain.Domain)
		if err != nil {
			return
		}
		domainModel.Domain = strings.ToLower(domainModel.Domain)
		if domain.Port == 0 {
			domain.Port = defaultHTTPPort
		}
		domainModel.Port = domain.Port
		domainModel.SSL = domain.SSL
		domainModel.WebsiteID = websiteID
		domainModels = append(domainModels, domainModel)
		if _, ok := existPort[domainModel.Port]; !ok {
			ports[domainModel.Port] = struct{}{}
		}
		if exist, _ := websiteDomainRepo.GetFirst(websiteDomainRepo.WithDomain(domainModel.Domain), websiteDomainRepo.WithWebsiteId(websiteID)); exist.ID == 0 {
			addDomains = append(addDomains, domainModel.Domain)
		}
	}
	for _, domain := range domainModels {
		if exist, _ := websiteDomainRepo.GetFirst(websiteDomainRepo.WithDomain(domain.Domain), websiteDomainRepo.WithPort(domain.Port)); exist.ID > 0 {
			website, _ := websiteRepo.GetFirst(repo.WithByID(exist.WebsiteID))
			err = websiteDomainInUseError(domain.Domain, domain.Port, website.PrimaryDomain)
			return
		}
	}

	for port := range ports {
		if port == defaultHTTPPort || port == defaultHTTPsPort {
			addPorts = append(addPorts, port)
			continue
		}
		if err = checkWebsitePort(defaultHTTPsPort, port, ""); err != nil {
			return
		}
		if existPorts, _ := websiteDomainRepo.GetBy(websiteDomainRepo.WithWebsiteId(websiteID), websiteDomainRepo.WithPort(port)); len(existPorts) == 0 {
			addPorts = append(addPorts, port)
		}
	}

	return
}

func checkWebsitePort(defaultHTTPsPort, port int, websiteType string) error {
	if existPorts, _ := websiteDomainRepo.GetBy(websiteDomainRepo.WithPort(port)); len(existPorts) > 0 {
		return nil
	}
	if websiteType == constant.Stream {
		websites, _ := websiteRepo.List(websiteRepo.WithType(constant.Stream))
		for _, website := range websites {
			ports := strings.Split(website.StreamPorts, ",")
			for _, p := range ports {
				pInt, _ := strconv.Atoi(p)
				if pInt == port {
					return nil
				}
			}
		}
	}

	errMap := make(map[string]interface{})
	errMap["port"] = port
	appInstall, _ := appInstallRepo.GetFirst(appInstallRepo.WithPort(port))
	if appInstall.ID > 0 {
		errMap["type"] = i18n.GetMsgByKey("TYPE_APP")
		errMap["name"] = appInstall.Name
		return buserr.WithMap("ErrPortExist", errMap, nil)
	}
	runtime, _ := runtimeRepo.GetFirst(context.Background(), runtimeRepo.WithPort(port))
	if runtime != nil {
		errMap["type"] = i18n.GetMsgByKey("TYPE_RUNTIME")
		errMap["name"] = runtime.Name
		return buserr.WithMap("ErrPortExist", errMap, nil)
	}
	if port != defaultHTTPsPort && common.ScanPort(port) {
		return buserr.WithDetail("ErrPortInUsed", port, nil)
	}
	return nil
}

// certificateDirectories accepts both legacy single paths and newline-separated paths.
func certificateDirectories(value string) []string {
	var dirs []string
	seen := make(map[string]bool)
	for _, dir := range strings.Split(value, "\n") {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		dir = filepath.Clean(dir)
		if !seen[dir] {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

func normalizeSSLSyncDir(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", nil
	}
	if !filepath.IsAbs(dir) || strings.ContainsRune(dir, 0) {
		return "", errors.New("certificate sync directory must be an absolute path")
	}
	return filepath.Clean(dir), nil
}

// Each file is replaced atomically; the certificate pair is not a filesystem transaction.
func writeSSLSyncFiles(dir, pem, key string) error {
	dir, err := normalizeSSLSyncDir(dir)
	if err != nil || dir == "" {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create certificate sync directory %q: %w", dir, err)
	}
	for _, item := range []struct{ name, content string }{{"privkey.pem", key}, {"fullchain.pem", pem}} {
		if err := replaceSSLSyncFile(dir, item.name, item.content); err != nil {
			return fmt.Errorf("sync certificate file %q: %w", filepath.Join(dir, item.name), err)
		}
	}
	return nil
}

func replaceSSLSyncFile(dir, name, content string) error {
	file, err := os.CreateTemp(dir, ".1panel-ssl-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.WriteString(content); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, name))
}

func saveCertificateFile(websiteSSL *model.WebsiteSSL, logger *log.Logger) error {
	if !websiteSSL.PushDir {
		return nil
	}
	var firstErr error
	fileOp := files.NewFileOp()
	for _, dir := range certificateDirectories(websiteSSL.Dir) {
		status := i18n.GetMsgByKey("Success")
		for _, file := range []struct{ name, content string }{
			{"privkey.pem", websiteSSL.PrivateKey},
			{"fullchain.pem", websiteSSL.Pem},
		} {
			if err := fileOp.SaveFile(path.Join(dir, file.name), file.content, constant.FilePerm); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				status = i18n.GetMsgByKey("Failed")
				logger.Printf("Push dir %s failed: %s", dir, err)
			}
		}
		logger.Println(i18n.GetMsgWithMap("PushDirLog", map[string]interface{}{"path": dir, "status": status}))
	}
	return firstErr
}

func GetSystemSSL() (bool, uint) {
	status, err := settingRepo.GetCoreValueByKey("SSL")
	if err != nil || (status != "Enable" && status != "Mux") {
		return false, 0
	}
	sslType, err := settingRepo.GetCoreValueByKey("SSLType")
	if err != nil || (sslType != "self" && sslType != "select") {
		return false, 0
	}
	value, err := settingRepo.GetCoreValueByKey("SSLID")
	if err != nil {
		return false, 0
	}
	id, err := strconv.ParseUint(value, 10, strconv.IntSize)
	if err != nil || id == 0 {
		return false, 0
	}
	return true, uint(id)
}

func UpdateSSLConfig(websiteSSL model.WebsiteSSL) error {
	websites, err := websiteRepo.GetBy(websiteRepo.WithWebsiteSSLID(websiteSSL.ID))
	if err != nil {
		return err
	}
	if len(websites) > 0 {
		for _, website := range websites {
			if err := createPemFile(website, websiteSSL); err != nil {
				return buserr.WithMap("ErrUpdateWebsiteSSL", map[string]interface{}{"name": website.PrimaryDomain, "err": err.Error()}, err)
			}
		}
		nginxInstall, err := getAppInstallByKey(constant.AppOpenresty)
		if err == nil {
			err = opNginx(nginxInstall.ContainerName, constant.NginxReload)
		}
		if err != nil {
			global.LOG.Warnf("Certificate for %s saved, but OpenResty reload failed: %v", websiteSSL.PrimaryDomain, err)
		}
	}
	if !global.IsMaster {
		return nil
	}
	enable, sslID := GetSystemSSL()
	if enable && sslID == websiteSSL.ID {
		fileOp := files.NewFileOp()
		secretDir := path.Join(global.Dir.DataDir, "secret")
		if err := fileOp.WriteFile(path.Join(secretDir, "server.crt"), strings.NewReader(websiteSSL.Pem), 0600); err != nil {
			global.LOG.Errorf("Failed to update the SSL certificate File for 1Panel System domain [%s] , err:%s", websiteSSL.PrimaryDomain, err.Error())
			return err
		}
		if err := fileOp.WriteFile(path.Join(secretDir, "server.key"), strings.NewReader(websiteSSL.PrivateKey), 0600); err != nil {
			global.LOG.Errorf("Failed to update the SSL certificate for 1Panel System domain [%s] , err:%s", websiteSSL.PrimaryDomain, err.Error())
			return err
		}
	}
	return nil
}

func ChangeHSTSConfig(enable bool, includeSubDomains bool, http3Enable bool, website model.Website) error {
	includeDir := GetSitePath(website, SiteProxyDir)
	fileOp := files.NewFileOp()
	if !fileOp.Stat(includeDir) {
		return nil
	}
	err := filepath.Walk(includeDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			if filepath.Ext(path) == ".conf" {
				par, err := parser.NewParser(path)
				if err != nil {
					return err
				}
				config, err := par.Parse()
				if err != nil {
					return err
				}
				config.FilePath = path
				directives := config.Directives
				location, ok := directives[0].(*components.Location)
				if !ok {
					return nil
				}
				//前置移除HSTS配置
				location.RemoveDirective("add_header", []string{"Strict-Transport-Security", "\"max-age=31536000\""})
				location.RemoveDirective("add_header", []string{"Strict-Transport-Security", "\"max-age=31536000; includeSubDomains\""})
				if enable {
					var hstsValue string
					if includeSubDomains {
						hstsValue = "\"max-age=31536000; includeSubDomains\""
					} else {
						hstsValue = "\"max-age=31536000\""
					}
					location.UpdateDirective("add_header", []string{"Strict-Transport-Security", hstsValue})
				}

				if http3Enable {
					location.UpdateDirective("add_header", []string{"Alt-Svc", "'h3=\":443\"; ma=2592000'"})
				} else {
					location.RemoveDirective("add_header", []string{"Alt-Svc", "'h3=\":443\"; ma=2592000'"})
				}
				if err = nginx.WriteConfig(config, nginx.IndentedStyle); err != nil {
					return buserr.WithErr("ErrUpdateBuWebsite", err)
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return nil
}

func checkSSLStatus(expireDate time.Time) string {
	now := time.Now()
	daysUntilExpiry := int(expireDate.Sub(now).Hours() / 24)

	if daysUntilExpiry < 0 {
		return "danger"
	} else if daysUntilExpiry <= 10 {
		return "warning"
	}
	return "success"
}

func getResourceContent(fileOp files.FileOp, resourcePath string) (string, error) {
	if fileOp.Stat(resourcePath) {
		content, err := fileOp.GetContent(resourcePath)
		if err != nil {
			return "", err
		}
		return string(content), nil
	}
	return "", nil
}

func GetWebSiteRootDir() string {
	siteSetting, _ := settingRepo.Get(settingRepo.WithByKey("WEBSITE_DIR"))
	dir := siteSetting.Value
	if dir == "" {
		dir = path.Join(global.Dir.DataDir, "www")
	}
	return dir
}

func GetSiteDir(alias string) string {
	return path.Join(GetWebSiteRootDir(), "sites", alias)
}

const (
	SiteConf              = "SiteConf"
	SiteAccessLog         = "access.log"
	SiteErrorLog          = "error.log"
	WebsiteRootDir        = "WebsiteRootDir"
	SiteDir               = "SiteDir"
	SiteIndexDir          = "SiteIndexDir"
	SiteProxyDir          = "SiteProxyDir"
	SiteSSLDir            = "SiteSSLDir"
	SiteReWritePath       = "SiteReWritePath"
	SiteRedirectDir       = "SiteRedirectDir"
	SiteCacheDir          = "SiteCacheDir"
	SiteConfDir           = "SiteConfDir"
	SitesRootDir          = "SitesRootDir"
	DefaultDir            = "DefaultDir"
	DefaultRewriteDir     = "DefaultRewriteDir"
	SiteRootAuthBasicPath = "SiteRootAuthBasicPath"
	SitePathAuthBasicDir  = "SitePathAuthBasicDir"
	SiteUpstreamDir       = "SiteUpstreamDir"
	SiteCorsPath          = "SiteCorsPath"
	StreamDir             = "StreamDir"
	StreamConf            = "StreamConf"
)

func GetWebsiteConfigPath(website model.Website) string {
	if website.Type != constant.Stream {
		return GetSitePath(website, SiteConf)
	}
	return GetSitePath(website, StreamConf)
}

func GetSitePath(website model.Website, confType string) string {
	switch confType {
	case SiteConf:
		return path.Join(GetWebSiteRootDir(), "conf.d", website.Alias+".conf")
	case StreamConf:
		return path.Join(GetWebSiteRootDir(), "stream.d", website.Alias+".conf")
	case SiteAccessLog:
		return path.Join(GetSiteDir(website.Alias), "log", "access.log")
	case SiteErrorLog:
		return path.Join(GetSiteDir(website.Alias), "log", "error.log")
	case SiteDir:
		return GetSiteDir(website.Alias)
	case SiteIndexDir:
		return path.Join(GetSiteDir(website.Alias), "index")
	case SiteCacheDir:
		return path.Join(GetSiteDir(website.Alias), "cache")
	case SiteProxyDir:
		return path.Join(GetSiteDir(website.Alias), "proxy")
	case SiteSSLDir:
		return path.Join(GetSiteDir(website.Alias), "ssl")
	case SiteReWritePath:
		return path.Join(GetSiteDir(website.Alias), "rewrite", website.Alias+".conf")
	case SiteRedirectDir:
		return path.Join(GetSiteDir(website.Alias), "redirect")
	case SiteRootAuthBasicPath:
		return path.Join(GetSiteDir(website.Alias), "auth_basic", "auth.pass")
	case SitePathAuthBasicDir:
		return path.Join(GetSiteDir(website.Alias), "path_auth")
	case SiteUpstreamDir:
		return path.Join(GetSiteDir(website.Alias), "upstream")
	case SiteCorsPath:
		return path.Join(GetSiteDir(website.Alias), "cors", "cors.conf")
	}
	return ""
}

func GetConfDir(website model.Website) string {
	if website.Type != constant.Stream {
		return GetOpenrestyDir(SiteConfDir)
	}
	return GetOpenrestyDir(StreamDir)
}

func GetOpenrestyDir(confType string) string {
	switch confType {
	case WebsiteRootDir:
		return GetWebSiteRootDir()
	case SiteConfDir:
		return path.Join(GetWebSiteRootDir(), "conf.d")
	case StreamDir:
		return path.Join(GetWebSiteRootDir(), "stream.d")
	case SitesRootDir:
		return path.Join(GetWebSiteRootDir(), "sites")
	case DefaultDir:
		return path.Join(GetWebSiteRootDir(), "default")
	case DefaultRewriteDir:
		return path.Join(GetWebSiteRootDir(), "default", "rewrite")
	}
	return ""
}

func openProxyCache(website model.Website) error {
	cacheDir := GetSitePath(website, SiteCacheDir)
	fileOp := files.NewFileOp()
	if !fileOp.Stat(cacheDir) {
		_ = fileOp.CreateDir(cacheDir, constant.DirPerm)
	}
	content, err := fileOp.GetContent(GetSitePath(website, SiteConf))
	if err != nil {
		return err
	}
	if strings.Contains(string(content), "proxy_cache_path") {
		return nil
	}
	proxyCachePath := fmt.Sprintf("/www/sites/%s/cache levels=1:2 keys_zone=proxy_cache_zone_of_%s:5m max_size=1g inactive=24h", website.Alias, website.Alias)
	return updateNginxConfig("", []dto.NginxParam{{Name: "proxy_cache_path", Params: []string{proxyCachePath}}}, &website)
}

func ConfigAllowIPs(ips []string, website model.Website) error {
	nginxFull, err := getNginxFull(&website)
	if err != nil {
		return err
	}
	nginxConfig := nginxFull.SiteConfig
	config := nginxFull.SiteConfig.Config
	server := config.FindServers()[0]
	server.RemoveDirective("allow", nil)
	server.RemoveDirective("deny", nil)
	if len(ips) > 0 {
		server.UpdateAllowIPs(ips)
	}
	if err := nginx.WriteConfig(config, nginx.IndentedStyle); err != nil {
		return err
	}
	return nginxCheckAndReload(nginxConfig.OldContent, config.FilePath, nginxFull.Install.ContainerName)
}

func GetAllowIps(website model.Website) []string {
	nginxFull, err := getNginxFull(&website)
	if err != nil {
		return nil
	}
	config := nginxFull.SiteConfig.Config
	server := config.FindServers()[0]
	dirs := server.GetDirectives()
	var ips []string
	for _, dir := range dirs {
		if dir.GetName() == "allow" {
			ips = append(ips, dir.GetParameters()...)
		}
	}
	return ips
}

func ConfigAIProxy(website model.Website) error {
	nginxFull, err := getNginxFull(&website)
	if err != nil {
		return nil
	}
	config := nginxFull.SiteConfig.Config
	server := config.FindServers()[0]
	dirs := server.GetDirectives()
	for _, dir := range dirs {
		if dir.GetName() == "location" && dir.GetParameters()[0] == "/" {
			server.UpdateRootProxyForAi([]string{fmt.Sprintf("http://%s", website.Proxy)})
		}
	}
	return nil
}

func handleDefaultOwn(dir string) {
	parentDir := path.Dir(dir)
	info, err := os.Stat(parentDir)
	if err != nil {
		return
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	uid, gid := -1, -1
	if ok {
		uid, gid = int(stat.Uid), int(stat.Gid)
	}
	_ = os.Chown(dir, uid, gid)
}

func getSystemProxy(useProxy bool) *dto.SystemProxy {
	if !useProxy {
		return nil
	}
	settingService := NewISettingService()
	systemProxy, _ := settingService.GetSystemProxy()
	return systemProxy
}

func hasHttp3(params []string) bool {
	for _, param := range params {
		if param == "quic" {
			return true
		}
	}
	return false
}

func hasDefaultServer(params []string) bool {
	for _, param := range params {
		if param == "default_server" {
			return true
		}
	}
	return false
}

func ParseDomain(domain string) (*model.WebsiteDomain, error) {
	host, portStr, err := net.SplitHostPort(domain)
	if err != nil {
		return &model.WebsiteDomain{
			Domain: domain,
			Port:   0,
		}, nil
	}

	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, fmt.Errorf("invalid port in domain %s: %v", domain, err)
	}
	return &model.WebsiteDomain{
		Domain: host,
		Port:   port,
	}, nil
}

func updateWebsiteConfig(website model.Website, updateFunc func(server *components.Server) error) error {
	configPath := GetSitePath(website, SiteConf)
	nginxContent, err := files.NewFileOp().GetContent(configPath)
	if err != nil {
		return err
	}

	config, err := parser.NewStringParser(string(nginxContent)).Parse()
	if err != nil {
		return err
	}
	config.FilePath = configPath
	servers := config.FindServers()
	if len(servers) == 0 {
		return errors.New("nginx config is not valid")
	}
	server := servers[0]
	if err := updateFunc(server); err != nil {
		return err
	}
	if err = nginx.WriteConfig(config, nginx.IndentedStyle); err != nil {
		return err
	}
	nginxInstall, err := getAppInstallByKey(constant.AppOpenresty)
	if err != nil {
		return err
	}
	return nginxCheckAndReload(string(nginxContent), configPath, nginxInstall.ContainerName)
}

func getServer(website model.Website) (*components.Server, error) {
	configPath := GetSitePath(website, SiteConf)
	nginxContent, err := files.NewFileOp().GetContent(configPath)
	if err != nil {
		return nil, err
	}

	config, err := parser.NewStringParser(string(nginxContent)).Parse()
	if err != nil {
		return nil, err
	}

	servers := config.FindServers()
	if len(servers) == 0 {
		return nil, errors.New("nginx config is not valid")
	}
	server := servers[0]
	return server, nil
}

func parseTimeString(input string) (int, string, error) {
	input = strings.TrimSpace(input)

	matches := re.GetRegex(re.DurationWithOptionalUnitPattern).FindStringSubmatch(input)

	if len(matches) < 2 {
		return 0, "", fmt.Errorf("invalid time format: %s", input)
	}

	value, err := strconv.Atoi(matches[1])
	if err != nil {
		return 0, "", fmt.Errorf("invalid number: %s", matches[1])
	}

	unit := matches[2]
	if unit == "" {
		unit = "s"
	}
	return value, unit, nil
}

func parseUpstreamServers(reqServers []dto.NginxUpstreamServer) []*components.UpstreamServer {
	var servers []*components.UpstreamServer
	for _, server := range reqServers {
		upstreamServer := &components.UpstreamServer{
			Address: server.Server,
		}
		parameters := make(map[string]string)
		if server.Weight > 0 {
			parameters["weight"] = strconv.Itoa(server.Weight)
		}
		if server.MaxFails > 0 {
			parameters["max_fails"] = strconv.Itoa(server.MaxFails)
		}
		if server.FailTimeout > 0 {
			parameters["fail_timeout"] = fmt.Sprintf("%d%s", server.FailTimeout, server.FailTimeoutUnit)
		}
		if server.MaxConns > 0 {
			parameters["max_conns"] = strconv.Itoa(server.MaxConns)
		}
		if server.Flag != "" {
			upstreamServer.Flags = []string{server.Flag}
		}
		upstreamServer.Parameters = parameters
		servers = append(servers, upstreamServer)
	}
	return servers
}

func getNginxUpstreamServers(upstreamServers []*components.UpstreamServer) []dto.NginxUpstreamServer {
	var servers []dto.NginxUpstreamServer
	for _, ups := range upstreamServers {
		server := dto.NginxUpstreamServer{
			Server: ups.Address,
		}
		parameters := ups.Parameters
		if weight, ok := parameters["weight"]; ok {
			num, err := strconv.Atoi(weight)
			if err == nil {
				server.Weight = num
			}
		}
		if maxFails, ok := parameters["max_fails"]; ok {
			num, err := strconv.Atoi(maxFails)
			if err == nil {
				server.MaxFails = num
			}
		}
		if failTimeout, ok := parameters["fail_timeout"]; ok {
			server.FailTimeout, server.FailTimeoutUnit, _ = parseTimeString(failTimeout)
		}
		if maxConns, ok := parameters["max_conns"]; ok {
			num, err := strconv.Atoi(maxConns)
			if err == nil {
				server.MaxConns = num
			}
		}
		for _, flag := range ups.Flags {
			server.Flag = flag
		}
		servers = append(servers, server)
	}
	return servers
}

func getManualWebsiteSSL(req request.WebsiteHTTPSOp) (model.WebsiteSSL, error) {
	var websiteSSL model.WebsiteSSL
	var (
		certificate string
		privateKey  string
	)
	switch req.ImportType {
	case "paste":
		certificate = req.Certificate
		privateKey = req.PrivateKey
	case "local":
		fileOp := files.NewFileOp()
		if !fileOp.Stat(req.PrivateKeyPath) {
			return websiteSSL, buserr.New("ErrSSLKeyNotFound")
		}
		if !fileOp.Stat(req.CertificatePath) {
			return websiteSSL, buserr.New("ErrSSLCertificateNotFound")
		}
		if content, err := fileOp.GetContent(req.PrivateKeyPath); err != nil {
			return websiteSSL, err
		} else {
			privateKey = string(content)
		}
		if content, err := fileOp.GetContent(req.CertificatePath); err != nil {
			return websiteSSL, err
		} else {
			certificate = string(content)
		}
	}

	privateKeyCertBlock, _ := pem.Decode([]byte(privateKey))
	if privateKeyCertBlock == nil {
		return websiteSSL, buserr.New("ErrSSLKeyFormat")
	}

	certBlock, _ := pem.Decode([]byte(certificate))
	if certBlock == nil {
		return websiteSSL, buserr.New("ErrSSLCertificateFormat")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return websiteSSL, err
	}
	websiteSSL.ExpireDate = cert.NotAfter
	websiteSSL.StartDate = cert.NotBefore
	websiteSSL.Type = cert.Issuer.CommonName
	if len(cert.Issuer.Organization) > 0 {
		websiteSSL.Organization = cert.Issuer.Organization[0]
	} else {
		websiteSSL.Organization = cert.Issuer.CommonName
	}
	if len(cert.DNSNames) > 0 {
		websiteSSL.PrimaryDomain = cert.DNSNames[0]
		websiteSSL.Domains = strings.Join(cert.DNSNames, ",")
	}
	websiteSSL.Provider = constant.Manual
	websiteSSL.PrivateKey = privateKey
	websiteSSL.Pem = certificate
	websiteSSL.Status = constant.SSLReady
	return websiteSSL, nil
}

type websitePHPImageInspector interface {
	ImageInspect(context.Context, string, ...client.ImageInspectOption) (image.InspectResponse, error)
}

// Let Docker resolve the full reference, including registries, tags, digests and IDs.
// A missing source image must not prevent switching away from that environment.
func validateWebsitePHPImage(ctx context.Context, inspector websitePHPImageInspector, reference, name string) error {
	if strings.TrimSpace(reference) == "" {
		return buserr.WithName("ErrImageNotExist", name)
	}
	_, err := inspector.ImageInspect(ctx, reference)
	if client.IsErrNotFound(err) {
		return buserr.WithName("ErrImageNotExist", name)
	}
	if err != nil {
		return fmt.Errorf("inspect PHP runtime %s image %s: %w", name, reference, err)
	}
	return nil
}
