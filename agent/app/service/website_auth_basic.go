package service

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/dto/response"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/cmd/server/nginx_conf"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx/components"
	"github.com/1Panel-dev/1Panel/agent/utils/nginx/parser"
	"golang.org/x/crypto/bcrypt"
)

func (w WebsiteService) GetAuthBasics(req request.NginxAuthReq) (res response.NginxAuthRes, err error) {
	var (
		website     model.Website
		authContent []byte
		nginxParams []response.NginxParam
	)
	website, err = websiteRepo.GetFirst(repo.WithByID(req.WebsiteID))
	if err != nil {
		return
	}
	absoluteAuthPath := GetSitePath(website, SiteRootAuthBasicPath)
	fileOp := files.NewFileOp()
	if !fileOp.Stat(absoluteAuthPath) {
		return
	}
	nginxParams, err = getNginxParamsByKeys(constant.NginxScopeServer, []string{"auth_basic"}, &website)
	if err != nil {
		return
	}
	res.Enable = len(nginxParams[0].Params) > 0
	authContent, err = fileOp.GetContent(absoluteAuthPath)
	authArray := strings.Split(string(authContent), "\n")
	for _, line := range authArray {
		if line == "" {
			continue
		}
		params := strings.Split(line, ":")
		auth := dto.NginxAuth{
			Username: params[0],
		}
		if len(params) == 3 {
			auth.Remark = params[2]
		}
		res.Items = append(res.Items, auth)
	}
	return
}

func (w WebsiteService) UpdateAuthBasic(req request.NginxAuthUpdate) (err error) {
	websiteListenMutation.Lock()
	defer websiteListenMutation.Unlock()
	var (
		website     model.Website
		params      []dto.NginxParam
		authContent []byte
		authArray   []string
	)
	website, err = websiteRepo.GetFirst(repo.WithByID(req.WebsiteID))
	if err != nil {
		return err
	}
	authPath := fmt.Sprintf("/www/sites/%s/auth_basic/auth.pass", website.Alias)
	absoluteAuthPath := GetSitePath(website, SiteRootAuthBasicPath)
	fileOp := files.NewFileOp()
	if !fileOp.Stat(path.Dir(absoluteAuthPath)) {
		_ = fileOp.CreateDir(path.Dir(absoluteAuthPath), constant.DirPerm)
	}
	if !fileOp.Stat(absoluteAuthPath) {
		_ = fileOp.CreateFile(absoluteAuthPath)
	}

	params = append(params, dto.NginxParam{Name: "auth_basic", Params: []string{`"Authentication"`}})
	params = append(params, dto.NginxParam{Name: "auth_basic_user_file", Params: []string{authPath}})
	authContent, err = fileOp.GetContent(absoluteAuthPath)
	if err != nil {
		return
	}
	if len(authContent) > 0 {
		authArray = strings.Split(string(authContent), "\n")
	}
	switch req.Operate {
	case "disable":
		return deleteNginxConfig(constant.NginxScopeServer, params, &website)
	case "enable":
		return updateNginxConfig(constant.NginxScopeServer, params, &website)
	case "create":
		for _, line := range authArray {
			authParams := strings.Split(line, ":")
			username := authParams[0]
			if username == req.Username {
				err = buserr.New("ErrUsernameIsExist")
				return
			}
		}
		var passwdHash []byte
		passwdHash, err = bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		if err != nil {
			return
		}
		line := fmt.Sprintf("%s:%s\n", req.Username, passwdHash)
		if req.Remark != "" {
			line = fmt.Sprintf("%s:%s:%s\n", req.Username, passwdHash, req.Remark)
		}
		authArray = append(authArray, line)
	case "edit":
		userExist := false
		for index, line := range authArray {
			authParams := strings.Split(line, ":")
			username := authParams[0]
			if username == req.Username {
				userExist = true
				var passwdHash []byte
				passwdHash, err = bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
				if err != nil {
					return
				}
				userPasswd := fmt.Sprintf("%s:%s\n", req.Username, passwdHash)
				if req.Remark != "" {
					userPasswd = fmt.Sprintf("%s:%s:%s\n", req.Username, passwdHash, req.Remark)
				}
				authArray[index] = userPasswd
			}
		}
		if !userExist {
			err = buserr.New("ErrUsernameIsNotExist")
			return
		}
	case "delete":
		deleteIndex := -1
		for index, line := range authArray {
			authParams := strings.Split(line, ":")
			username := authParams[0]
			if username == req.Username {
				deleteIndex = index
			}
		}
		if deleteIndex < 0 {
			return
		}
		authArray = append(authArray[:deleteIndex], authArray[deleteIndex+1:]...)
	}

	var passFile *os.File
	passFile, err = os.Create(absoluteAuthPath)
	if err != nil {
		return
	}
	defer passFile.Close()
	writer := bufio.NewWriter(passFile)
	for _, line := range authArray {
		if line == "" {
			continue
		}
		_, err = writer.WriteString(line + "\n")
		if err != nil {
			return
		}
	}
	err = writer.Flush()
	if err != nil {
		return
	}
	authContent, err = fileOp.GetContent(absoluteAuthPath)
	if err != nil {
		return
	}
	if len(authContent) == 0 {
		if err = deleteNginxConfig(constant.NginxScopeServer, params, &website); err != nil {
			return
		}
	}
	return
}

func (w WebsiteService) GetPathAuthBasics(req request.NginxAuthReq) (res []response.NginxPathAuthRes, err error) {
	websiteListenMutation.Lock()
	defer websiteListenMutation.Unlock()
	var (
		website     model.Website
		authContent []byte
	)
	website, err = websiteRepo.GetFirst(repo.WithByID(req.WebsiteID))
	if err != nil {
		return
	}
	absoluteAuthDir := GetSitePath(website, SitePathAuthBasicDir)
	passDir := path.Join(absoluteAuthDir, "pass")
	if err := checkPathAuthDirs(absoluteAuthDir); err != nil {
		return nil, pathAuthConfigError(err)
	}

	entries, err := os.ReadDir(absoluteAuthDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".conf") {
			name := strings.TrimSuffix(entry.Name(), ".conf")
			pathAuth := dto.NginxPathAuth{
				Name: name,
			}
			passPath := path.Join(passDir, name+".pass")
			// A site can include administrator-owned snippets alongside panel rules.
			info, err := os.Lstat(passPath)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() {
				continue
			}
			configPath := path.Join(absoluteAuthDir, entry.Name())
			content, err := os.ReadFile(configPath)
			if err != nil {
				return nil, err
			}
			config, err := parsePathAuthConfig(content)
			if err != nil {
				return nil, err
			}
			location, err := managedPathAuthLocation(config)
			if err != nil {
				continue
			}
			pathAuth.Path = strings.TrimPrefix(location.Match, "^")
			authContent, err = os.ReadFile(passPath)
			if err != nil {
				return nil, err
			}
			authArray := strings.Split(string(authContent), "\n")
			for _, line := range authArray {
				if line == "" {
					continue
				}
				params := strings.Split(line, ":")
				pathAuth.Username = params[0]
				if len(params) == 3 {
					pathAuth.Remark = params[2]
				}
			}
			res = append(res, response.NginxPathAuthRes{
				NginxPathAuth: pathAuth,
			})
		}
	}
	return
}

func (w WebsiteService) UpdatePathAuthBasic(req request.NginxPathAuthUpdate) error {
	websiteListenMutation.Lock()
	defer websiteListenMutation.Unlock()
	if req.Name == "" || req.Name == "." || path.Base(req.Name) != req.Name || strings.Contains(req.Name, "..") {
		return buserr.New("ErrInvalidParams")
	}
	if req.Operate != "edit" && req.Operate != "delete" && (req.Operate != "create" || strings.TrimSpace(req.Path) == "") {
		return buserr.New("ErrInvalidParams")
	}
	website, err := websiteRepo.GetFirst(repo.WithByID(req.WebsiteID))
	if err != nil {
		return err
	}
	install, err := getAppInstallByKey(constant.AppOpenresty)
	if err != nil {
		return err
	}
	sitePath := GetSitePath(website, SiteConf)
	siteBefore, err := os.ReadFile(sitePath)
	if err != nil {
		return err
	}
	siteConfig, err := parsePathAuthConfig(siteBefore)
	if err != nil {
		return pathAuthConfigError(fmt.Errorf("%s: %w", sitePath, err))
	}
	server, err := singlePathAuthServer(siteConfig)
	if err != nil {
		return pathAuthConfigError(fmt.Errorf("%s: %w", sitePath, err))
	}
	authDir := GetSitePath(website, SitePathAuthBasicDir)
	confPath := path.Join(authDir, req.Name+".conf")
	passPath := path.Join(authDir, "pass", req.Name+".pass")
	apply := func(changes []pathAuthFileChange) error {
		return applyPathAuthFiles(changes, func(operation string) error {
			return opNginx(install.ContainerName, operation)
		})
	}
	if err := checkPathAuthDirs(authDir); err != nil {
		return pathAuthConfigError(err)
	}
	passBefore, err := readPathAuthRegularFile(passPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if req.Operate == "delete" {
		confBefore, err := readPathAuthRegularFile(confPath)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if confBefore == nil && passBefore == nil {
			return nil
		}
		if confBefore == nil || passBefore == nil {
			return pathAuthConfigError(fmt.Errorf("incomplete path authentication rule %s", req.Name))
		}
		config, err := parsePathAuthConfig(confBefore)
		if err != nil {
			return pathAuthConfigError(fmt.Errorf("%s: %w", confPath, err))
		}
		if _, err = validateManagedPathAuthConfig(config, website.Alias, req.Name, server); err != nil {
			return pathAuthConfigError(fmt.Errorf("%s: %w", confPath, err))
		}
		return apply([]pathAuthFileChange{{path: confPath, before: confBefore}, {path: passPath, before: passBefore}})
	}
	php := findServerPHPLocation(server)
	// All rules share one include. Bring the sibling rules up to date before moving it.
	configs, originals, siblingLocations, err := collectPathAuthConfigs(files.NewFileOp(), authDir, php != nil, "", server, server, false)
	if err != nil {
		return pathAuthConfigError(err)
	}
	if len(originals) > 0 && !hasPathAuthInclude(server, website.Alias) {
		return pathAuthConfigError(fmt.Errorf("%s: missing managed path auth include for existing files", sitePath))
	}
	confBefore := originals[confPath]
	var config *components.Config
	var location *components.Location
	if req.Operate == "create" {
		if passBefore != nil || confBefore != nil {
			return buserr.New("ErrNameIsExist")
		}
		config, err = parser.NewStringParser(string(nginx_conf.PathAuth)).Parse()
		if err != nil {
			return err
		}
		location = config.Directives[0].(*components.Location)
		applyPathAuthLocationMatch(location, req.Path)
		location.UpdateDirective("auth_basic_user_file", []string{path.Join("/www/sites", website.Alias, "path_auth/pass", req.Name+".pass")})
	} else {
		if confBefore == nil {
			return fmt.Errorf("%s: %w", confPath, os.ErrNotExist)
		}
		config, err = parsePathAuthConfig(confBefore)
		if err != nil {
			return pathAuthConfigError(err)
		}
		location, err = validateManagedPathAuthConfig(config, website.Alias, req.Name, server)
		if err != nil {
			return pathAuthConfigError(err)
		}
		// The form only sends the displayed path. Keep its actual modifier and
		// expression when changing credentials for a rule saved by an older agent.
		if req.Path != "" && strings.TrimPrefix(strings.TrimSpace(req.Path), "^") != strings.TrimPrefix(location.Match, "^") {
			applyPathAuthLocationMatch(location, req.Path)
		}
	}
	if err := syncPathAuthHandlers(location, server, php != nil, ""); err != nil {
		return pathAuthConfigError(err)
	}
	authLocations := make([]*components.Location, 0, len(siblingLocations)+1)
	for filePath, loc := range siblingLocations {
		if filePath != confPath {
			authLocations = append(authLocations, loc)
		}
	}
	authLocations = append(authLocations, location)
	changed, err := ensurePathAuthInclude(server, website.Alias, authLocations...)
	if err != nil {
		return pathAuthConfigError(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	line := fmt.Sprintf("%s:%s", req.Username, hash)
	if req.Remark != "" {
		line += ":" + req.Remark
	}
	if err = os.MkdirAll(path.Dir(passPath), constant.DirPerm); err != nil {
		return err
	}
	changes := []pathAuthFileChange{{path: passPath, before: passBefore, after: []byte(line + "\n")}}
	for _, sibling := range configs {
		if sibling.FilePath != confPath {
			changes = append(changes, pathAuthFileChange{path: sibling.FilePath, before: originals[sibling.FilePath], after: []byte(nginx.DumpConfig(sibling, nginx.IndentedStyle))})
		}
	}
	changes = append(changes, pathAuthFileChange{path: confPath, before: confBefore, after: []byte(nginx.DumpConfig(config, nginx.IndentedStyle))})
	if changed {
		changes = append(changes, pathAuthFileChange{path: sitePath, before: siteBefore, after: []byte(nginx.DumpConfig(siteConfig, nginx.IndentedStyle))})
	}
	return apply(changes)
}

func pathAuthConfigError(err error) error {
	return buserr.WithDetail("ErrWebsitePathAuthConfig", err.Error(), err)
}

func checkPathAuthDirs(authDir string) error {
	for _, name := range []string{authDir, path.Join(authDir, "pass")} {
		info, err := os.Lstat(name)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("expected regular path auth directory: %s", name)
		}
	}
	return nil
}

func readPathAuthRegularFile(name string) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected regular path auth file: %s", name)
	}
	return os.ReadFile(name)
}

const (
	phpLocationMatch              = "~ [^/]\\.php(/|$)"
	defaultSensitiveDenyMatch     = `^/(\.user.ini|\.htaccess|\.git|\.env|\.svn|\.project|LICENSE|README.md)`
	defaultSensitiveDenyDirective = `~ ^/(\.user.ini|\.htaccess|\.git|\.env|\.svn|\.project|LICENSE|README.md)`
)

func hasRegexMeta(pathVal string) bool {
	return strings.ContainsAny(pathVal, "*?()[]|$\\+{}")
}

func applyPathAuthLocationMatch(location *components.Location, rawPath string) {
	if location == nil {
		return
	}
	trimmed := strings.TrimPrefix(strings.TrimSpace(rawPath), "^")
	if trimmed == "" || hasRegexMeta(trimmed) {
		location.ChangePath("~*", fmt.Sprintf("^%s", trimmed))
		return
	}
	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}
	location.ChangePath("^~", trimmed)
}

func findServerPHPLocation(server *components.Server) components.IDirective {
	if server == nil {
		return nil
	}
	for _, dir := range server.Directives {
		if dir.GetName() == "location" && strings.Join(dir.GetParameters(), " ") == phpLocationMatch && dir.GetBlock() != nil {
			return dir
		}
	}
	return nil
}

func isPathAuthInclude(dir components.IDirective, alias string) bool {
	params := dir.GetParameters()
	return dir.GetName() == "include" && len(params) == 1 &&
		strings.Trim(params[0], "\"'") == path.Join("/www/sites", alias, "path_auth/*.conf")
}

func hasPathAuthInclude(server *components.Server, alias string) bool {
	return slices.ContainsFunc(server.Directives, func(dir components.IDirective) bool {
		return isPathAuthInclude(dir, alias)
	})
}

// Keep the managed include between the server's deny locations and its PHP
// handler. Removing just this include leaves all other directives in order.
func ensurePathAuthInclude(server *components.Server, alias string, authLocs ...*components.Location) (bool, error) {
	include := path.Join("/www/sites", alias, "path_auth/*.conf")
	directives := make([]components.IDirective, 0, len(server.Directives)+1)
	firstInclude, includeCount, lastDeny, php := -1, 0, -1, -1
	var existing components.IDirective
	for _, dir := range server.Directives {
		params := dir.GetParameters()
		if dir.GetName() == "satisfy" && len(params) == 1 && strings.EqualFold(strings.Trim(params[0], `"'`), "any") {
			return false, fmt.Errorf("cannot guarantee path authentication with satisfy any at line %d", dir.GetLine())
		}
		if isPathAuthInclude(dir, alias) {
			includeCount++
			if existing == nil {
				firstInclude, existing = len(directives), dir
			}
			continue
		}
		deniesAll, mixed := classifyPathAuthDeny(dir)
		if mixed {
			return false, fmt.Errorf("regex location mixes denial with other directives at line %d", dir.GetLine())
		}
		if deniesAll {
			lastDeny = len(directives)
		}
		if dir.GetName() == "location" && strings.Join(params, " ") == phpLocationMatch {
			if php >= 0 {
				return false, fmt.Errorf("multiple PHP handlers near line %d", dir.GetLine())
			}
			php = len(directives)
		}
		directives = append(directives, dir)
	}
	if php < 0 {
		php = len(directives)
	}
	if lastDeny >= php {
		return false, fmt.Errorf("deny location at line %d follows the PHP handler", directives[lastDeny].GetLine())
	}
	if existing == nil {
		firstInclude = len(directives)
		existing = &components.Directive{Name: "include", Parameters: []string{include}}
	}
	place := min(max(firstInclude, lastDeny+1), php)
	managedStop := server.ManagedStopPageLocation()
	for i, dir := range directives {
		params := dir.GetParameters()
		switch dir.GetName() {
		case "include":
			if len(params) != 1 {
				return false, fmt.Errorf("unrecognized include at line %d", dir.GetLine())
			}
			if err := checkPathAuthSiteInclude(alias, strings.Trim(params[0], "\"'"), authLocs); err != nil {
				return false, fmt.Errorf("include at line %d: %w", dir.GetLine(), err)
			}
		case "location":
			if dir == managedStop || isDefaultPathAuthACMELocation(dir) || strings.Join(params, " ") == phpLocationMatch {
				continue
			}
			block := dir.GetBlock()
			if block == nil || len(params) == 0 {
				return false, fmt.Errorf("invalid location at line %d", dir.GetLine())
			}
			if len(block.FindDirectives("fastcgi_pass")) != 0 {
				return false, fmt.Errorf("unrecognized PHP handler at line %d", dir.GetLine())
			}
			if isSimplePathAuthLocation(dir) && strings.Trim(params[0], `"'`) == "/" {
				continue
			}
			if deniesAll, _ := classifyPathAuthDeny(dir); deniesAll {
				continue
			}
			if pathAuthLocationConflicts(dir, authLocs, i < max(place, firstInclude), false) {
				return false, fmt.Errorf("competing location at line %d", dir.GetLine())
			}
		}
	}
	if place == firstInclude && includeCount == 1 {
		return false, nil
	}
	server.Directives = slices.Insert(directives, place, existing)
	return true, nil
}

func isDefaultPathAuthACMELocation(dir components.IDirective) bool {
	if !slices.Equal(dir.GetParameters(), []string{"^~", "/.well-known/acme-challenge"}) || dir.GetBlock() == nil {
		return false
	}
	children := dir.GetBlock().GetDirectives()
	return len(children) == 2 && children[0].GetName() == "allow" && slices.Equal(children[0].GetParameters(), []string{"all"}) &&
		children[1].GetName() == "root" && slices.Equal(children[1].GetParameters(), []string{"/usr/share/nginx/html"})
}

func isSimplePathAuthLocation(dir components.IDirective) bool {
	params := dir.GetParameters()
	if len(params) != 1 || dir.GetBlock() == nil {
		return false
	}
	match := strings.Trim(params[0], "\"'")
	if !strings.HasPrefix(match, "/") && !strings.HasPrefix(match, "@") {
		return false
	}
	return len(dir.GetBlock().FindDirectives("location")) == 0 && len(dir.GetBlock().FindDirectives("include")) == 0
}

func pathAuthPrefixOverlap(a, b string) bool {
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

func staticAuthRegexPrefix(pattern string) string {
	rest, ok := strings.CutPrefix(pattern, "^")
	if !ok || !strings.HasPrefix(rest, "/") || strings.Contains(rest, "|") {
		return ""
	}
	if i := strings.IndexAny(rest, `\.+*?()[]{}^$`); i >= 0 {
		if i > 0 && (rest[i] == '*' || rest[i] == '?' || rest[i] == '{') {
			i--
		}
		rest = rest[:i]
	}
	if !strings.HasPrefix(rest, "/") {
		return ""
	}
	return rest
}

func pathAuthLocationConflicts(other components.IDirective, authLocs []*components.Location, beforeInclude, inAuxiliaryInclude bool) bool {
	block := other.GetBlock()
	params := other.GetParameters()
	if block == nil || len(params) == 0 {
		return true
	}
	if len(block.FindDirectives("location")) > 0 || len(block.FindDirectives("include")) > 0 || len(block.FindDirectives("fastcgi_pass")) > 0 {
		return true
	}
	var mod, match string
	switch len(params) {
	case 1:
		match = strings.Trim(params[0], "\"'")
		if strings.HasPrefix(match, "@") {
			return false
		}
		if !strings.HasPrefix(match, "/") {
			return true
		}
	case 2:
		mod, match = params[0], strings.Trim(params[1], "\"'")
		if mod != "=" && mod != "^~" && mod != "~" && mod != "~*" {
			return true
		}
		if (mod == "=" || mod == "^~") && !strings.HasPrefix(match, "/") {
			return true
		}
	default:
		return true
	}
	for _, auth := range authLocs {
		if auth == nil {
			continue
		}
		switch auth.Modifier {
		case "^~":
			switch mod {
			case "=":
				if strings.HasPrefix(match, auth.Match) {
					return true
				}
			case "", "^~":
				if pathAuthPrefixOverlap(match, auth.Match) {
					return true
				}
			}
		case "~", "~*":
			caseInsensitive := auth.Modifier == "~*"
			staticPrefix := staticAuthRegexPrefix(auth.Match)
			switch mod {
			case "=":
				expr := auth.Match
				if caseInsensitive {
					expr = "(?i)" + expr
				}
				re, err := regexp.Compile(expr)
				if err != nil || re.MatchString(match) {
					return true
				}
			case "", "^~":
				if staticPrefix == "" {
					return true
				}
				left, right := match, staticPrefix
				if caseInsensitive {
					left, right = strings.ToLower(left), strings.ToLower(right)
				}
				if pathAuthPrefixOverlap(left, right) {
					return true
				}
			case "~", "~*":
				if beforeInclude || inAuxiliaryInclude {
					otherPrefix := staticAuthRegexPrefix(match)
					if staticPrefix == "" || otherPrefix == "" {
						return true
					}
					left, right := otherPrefix, staticPrefix
					if caseInsensitive || mod == "~*" {
						left, right = strings.ToLower(left), strings.ToLower(right)
					}
					if pathAuthPrefixOverlap(left, right) {
						return true
					}
				}
			}
		default:
			return true
		}
	}
	return false
}

// The panel's auxiliary includes may contain user edits. Look at the current
// files for locations that could take precedence over path authentication.
func checkPathAuthSiteInclude(alias, include string, authLocs []*components.Location) error {
	prefix := path.Join("/www/sites", alias) + "/"
	relative, ok := strings.CutPrefix(include, prefix)
	if !ok || !slices.Contains([]string{"rewrite/" + alias + ".conf", "redirect/*.conf", "proxy/*.conf", "cors/cors.conf"}, relative) {
		return fmt.Errorf("unrecognized site include %s", include)
	}
	pattern := filepath.Join(GetSiteDir(alias), relative)
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return err
	}
	if len(matches) == 0 && !strings.Contains(pattern, "*") {
		return fmt.Errorf("missing site include %s", include)
	}
	for _, name := range matches {
		info, err := os.Lstat(name)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("expected regular site include %s", name)
		}
		content, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		cfg, err := parsePathAuthConfig(content)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		for _, loc := range cfg.Block.FindDirectives("location") {
			if pathAuthLocationConflicts(loc, authLocs, false, true) {
				return fmt.Errorf("site include %s contains a competing location at line %d", name, loc.GetLine())
			}
		}
		for _, kind := range []string{"include", "fastcgi_pass"} {
			if dirs := cfg.Block.FindDirectives(kind); len(dirs) > 0 {
				return fmt.Errorf("site include %s contains %s at line %d", name, kind, dirs[0].GetLine())
			}
		}
	}
	return nil
}

func classifyPathAuthDeny(dir components.IDirective) (deniesAll, mixed bool) {
	if dir == nil || dir.GetName() != "location" || dir.GetBlock() == nil {
		return false, false
	}
	params := dir.GetParameters()
	if len(params) != 2 || (params[0] != "~" && params[0] != "~*") || strings.Join(params, " ") == phpLocationMatch {
		return false, false
	}
	hasDeny, hasOther := false, false
	for _, child := range dir.GetBlock().GetDirectives() {
		if isPathAuthDenial(child) {
			hasDeny = true
			continue
		}
		switch child.GetName() {
		case "access_log", "error_log", "log_not_found":
			continue
		}
		hasOther = true
		if nested := child.GetBlock(); nested != nil {
			hasDeny = hasDeny || slices.ContainsFunc(nested.FindDirectives("return"), isPathAuthDenial) ||
				slices.ContainsFunc(nested.FindDirectives("deny"), isPathAuthDenial)
		}
	}
	return hasDeny && !hasOther, hasDeny && hasOther
}

func isPathAuthDenial(dir components.IDirective) bool {
	params := dir.GetParameters()
	return dir.GetName() == "deny" && slices.Equal(params, []string{"all"}) ||
		dir.GetName() == "return" && len(params) > 0 && (params[0] == "403" || params[0] == "404")
}

func findServerSensitiveDenyLocations(server *components.Server) []components.IDirective {
	if server == nil {
		return []components.IDirective{newDefaultSensitiveDenyLocation()}
	}
	var denyLocations []components.IDirective
	for _, dir := range server.Directives {
		if deniesAll, _ := classifyPathAuthDeny(dir); deniesAll {
			denyLocations = append(denyLocations, dir)
		}
	}
	return denyLocations
}

func newDefaultSensitiveDenyLocation() components.IDirective {
	return &components.Directive{
		Name:       "location",
		Parameters: []string{"~", defaultSensitiveDenyMatch},
		Block: &components.Block{
			Directives: []components.IDirective{
				&components.Directive{
					Name:       "return",
					Parameters: []string{"404"},
				},
			},
		},
	}
}

func syncPathAuthSensitiveDeny(location *components.Location, server *components.Server) error {
	if location == nil {
		return nil
	}
	denyLocations := findServerSensitiveDenyLocations(server)
	if len(denyLocations) == 0 {
		return nil
	}
	denyKeys := make(map[string]struct{}, len(denyLocations)+1)
	denyKeys[defaultSensitiveDenyDirective] = struct{}{}
	seenClone := make(map[string]struct{}, len(denyLocations))
	clonedDenies := make([]components.IDirective, 0, len(denyLocations))
	for _, dir := range denyLocations {
		key := strings.Join(dir.GetParameters(), " ")
		if _, seen := seenClone[key]; seen {
			continue
		}
		seenClone[key] = struct{}{}
		denyKeys[key] = struct{}{}
		cloned, err := cloneNginxDirective(dir)
		if err != nil {
			return err
		}
		clonedDenies = append(clonedDenies, cloned)
	}

	var (
		beforePHP   []components.IDirective
		phpAndAfter []components.IDirective
		seenPHP     bool
	)
	for _, dir := range location.Directives {
		if dir.GetName() == "location" {
			key := strings.Join(dir.GetParameters(), " ")
			if _, isDeny := denyKeys[key]; isDeny {
				continue
			}
			if key == phpLocationMatch {
				seenPHP = true
			}
		}
		if seenPHP {
			phpAndAfter = append(phpAndAfter, dir)
		} else {
			beforePHP = append(beforePHP, dir)
		}
	}
	next := make([]components.IDirective, 0, len(beforePHP)+len(clonedDenies)+len(phpAndAfter))
	next = append(next, beforePHP...)
	next = append(next, clonedDenies...)
	next = append(next, phpAndAfter...)
	location.Directives = next
	return nil
}

func cloneNginxDirective(dir components.IDirective) (components.IDirective, error) {
	dumped := nginx.DumpDirective(dir, nginx.IndentedStyle)
	parsed, err := parser.NewStringParser(dumped).Parse()
	if err != nil {
		return nil, err
	}
	if len(parsed.Directives) == 0 {
		return nil, fmt.Errorf("failed to clone nginx directive")
	}
	return parsed.Directives[0], nil
}

func syncPathAuthLocationPHP(location *components.Location, enablePHP bool, proxy string, serverPHPLoc components.IDirective) error {
	if location == nil {
		return nil
	}
	filtered := make([]components.IDirective, 0, len(location.Directives)+1)
	for _, dir := range location.Directives {
		if dir.GetName() != "location" || strings.Join(dir.GetParameters(), " ") != phpLocationMatch {
			filtered = append(filtered, dir)
		}
	}
	if enablePHP {
		var php components.IDirective
		if serverPHPLoc != nil {
			// PHP settings are inherited from the website, but a nested
			// authentication directive would replace the directory's policy.
			for _, d := range serverPHPLoc.GetBlock().GetDirectives() {
				p := d.GetParameters()
				if d.GetName() == "auth_basic" || d.GetName() == "auth_basic_user_file" || (d.GetName() == "satisfy" && len(p) == 1 && p[0] == "any") {
					return fmt.Errorf("conflicting PHP access policy at line %d", d.GetLine())
				}
			}
			cloned, err := cloneNginxDirective(serverPHPLoc)
			if err != nil {
				return err
			}
			php = cloned
			if proxy != "" {
				php.GetBlock().UpdateDirective("fastcgi_pass", []string{proxy})
			}
		} else if proxy != "" {
			php = components.NewPHPProxyDirective([]string{proxy}, "")
		}
		if php != nil {
			filtered = append(filtered, php)
		}
	}
	location.Directives = filtered
	return nil
}

func collectSyncedPathAuthConfigs(
	fileOp files.FileOp,
	authDir string,
	enablePHP bool,
	proxy string,
	server *components.Server,
	previous ...*components.Server,
) ([]*components.Config, map[string][]byte, error) {
	owner := server
	if len(previous) > 0 {
		owner = previous[0]
	}
	configs, oldContents, _, err := collectPathAuthConfigs(fileOp, authDir, enablePHP, proxy, server, owner, false)
	return configs, oldContents, err
}

func collectPathAuthConfigs(
	fileOp files.FileOp,
	authDir string,
	enablePHP bool,
	proxy string,
	server *components.Server,
	owner *components.Server,
	backfillOnly bool,
) ([]*components.Config, map[string][]byte, map[string]*components.Location, error) {
	alias := filepath.Base(filepath.Dir(authDir))
	if err := checkPathAuthDirs(authDir); err != nil {
		return nil, nil, nil, err
	}
	entries, err := os.ReadDir(authDir)
	if os.IsNotExist(err) {
		return nil, nil, nil, nil
	}
	if err != nil {
		return nil, nil, nil, err
	}
	var syncedConfigs []*components.Config
	oldContents := make(map[string][]byte)
	locations := make(map[string]*components.Location)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".conf") {
			continue
		}
		confPath := path.Join(authDir, entry.Name())
		passFile := path.Join(authDir, "pass", strings.TrimSuffix(entry.Name(), ".conf")+".pass")
		for _, file := range []string{confPath, passFile} {
			info, err := os.Lstat(file)
			if file == passFile && os.IsNotExist(err) {
				return nil, nil, nil, fmt.Errorf("%s: missing paired credential file %s: %w", confPath, passFile, os.ErrNotExist)
			}
			if err != nil {
				return nil, nil, nil, err
			}
			if !info.Mode().IsRegular() {
				return nil, nil, nil, fmt.Errorf("expected regular path auth file: %s", file)
			}
		}
		content, err := fileOp.GetContent(confPath)
		if err != nil {
			return nil, nil, nil, err
		}
		config, err := parsePathAuthConfig(content)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", confPath, err)
		}
		if backfillOnly {
			loc, err := managedPathAuthLocation(config)
			if err != nil {
				return nil, nil, nil, fmt.Errorf("%s: %w", confPath, err)
			}
			if len(loc.FindDirectives("proxy_pass")) > 0 {
				oldContents[confPath] = content
				locations[confPath] = loc
				continue
			}
		}
		location, err := validateManagedPathAuthConfig(config, alias, strings.TrimSuffix(entry.Name(), ".conf"), owner)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", confPath, err)
		}
		oldContents[confPath] = content
		before := nginx.DumpConfig(config, nginx.IndentedStyle)
		if err = syncPathAuthHandlers(location, server, enablePHP, proxy); err != nil {
			return nil, nil, nil, err
		}
		locations[confPath] = location
		if before != nginx.DumpConfig(config, nginx.IndentedStyle) {
			config.FilePath = confPath
			syncedConfigs = append(syncedConfigs, config)
		}
	}
	return syncedConfigs, oldContents, locations, nil
}
