package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const composeUpgradeCurrent = `services:
  demo:
    image: demo:1.0
    deploy:
      resources:
        limits:
          cpus: ${CPUS}
          memory: ${MEMORY_LIMIT}
`

func composeUpgradeDB(t *testing.T, resourceURL string) (*gorm.DB, model.App, model.AppInstall, []model.AppDetail) {
	t.Helper()
	db := iconSyncDB(t)
	if err := db.AutoMigrate(&model.AppIgnoreUpgrade{}); err != nil {
		t.Fatal(err)
	}
	app := model.App{Key: "demo", Name: "Demo", Type: "runtime", Resource: constant.AppResourceRemote, CrossVersionUpdate: true}
	if err := db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	var details []model.AppDetail
	for _, version := range []string{"1.1", "1.0", "1.3", "1.2"} {
		detail := model.AppDetail{
			AppId: app.ID, Version: version, LastModified: 42, Params: `{"formFields":[]}`, Status: constant.AppNormal,
			DownloadUrl: resourceURL + "/demo/" + version + "/demo-" + version + ".tar.gz",
		}
		if err := db.Create(&detail).Error; err != nil {
			t.Fatal(err)
		}
		details = append(details, detail)
	}
	if err := db.Create(&model.AppIgnoreUpgrade{AppID: app.ID, AppDetailID: details[2].ID, Scope: "version"}).Error; err != nil {
		t.Fatal(err)
	}
	install := model.AppInstall{
		AppId: app.ID, AppDetailId: details[1].ID, Name: "demo-install", Version: "1.0", App: app,
		ServiceName: "demo", ContainerName: "demo-container", Status: constant.StatusRunning,
		Env: `{"CONTAINER_NAME":"demo-container"}`, DockerCompose: composeUpgradeCurrent,
	}
	if err := db.Omit(clause.Associations).Create(&install).Error; err != nil {
		t.Fatal(err)
	}
	return db, app, install, details
}

func TestUpgradeComposeLoadsOnlyEffectiveTarget(t *testing.T) {
	var mu sync.Mutex
	requests := make(map[string]int)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests[r.URL.Path]++
		mu.Unlock()
		if r.URL.Query().Get("v") != "42" {
			t.Errorf("missing synchronized version: %s", r.URL)
		}
		version := strings.Split(r.URL.Path, "/")[2]
		_, _ = fmt.Fprintf(w, "services:\n  source:\n    image: demo:%s\n", version)
	}))
	t.Cleanup(server.Close)
	db, _, install, details := composeUpgradeDB(t, server.URL)
	// An unselected bad cached template must not prevent listing or default preview.
	if err := db.Model(&details[0]).UpdateColumn("docker_compose", "invalid: [").Error; err != nil {
		t.Fatal(err)
	}
	service := NewIAppInstalledService()
	noCompose := false
	versions, err := service.GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID, LoadCompose: &noCompose})
	if err != nil || len(versions) != 2 || versions[0].Version != "1.2" || versions[1].Version != "1.1" {
		t.Fatalf("pure versions did not preserve filtering/sorting: %+v, %v", versions, err)
	}
	for _, version := range versions {
		if version.DockerCompose != "" {
			t.Fatal("pure version request returned a rendered template")
		}
	}
	if len(requests) != 0 {
		t.Fatalf("pure version request fetched templates: %v", requests)
	}
	for i := 0; i < 2; i++ {
		versions, err = service.GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID})
		if err != nil || len(versions) != 2 || !strings.Contains(versions[0].DockerCompose, "demo:1.2") || versions[1].DockerCompose != "" {
			t.Fatalf("default target preview = %+v, %v", versions, err)
		}
	}
	if requests["/demo/1.2/docker-compose.yml"] != 1 || len(requests) != 1 {
		t.Fatalf("default preview did not reuse only its own cache: %v", requests)
	}
	if err := db.Model(&details[0]).UpdateColumn("docker_compose", "").Error; err != nil {
		t.Fatal(err)
	}
	versions, err = service.GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID, UpdateVersion: "1.1"})
	if err != nil || !strings.Contains(versions[1].DockerCompose, "demo:1.1") || versions[0].DockerCompose != "" {
		t.Fatalf("selected target preview = %+v, %v", versions, err)
	}
	if requests["/demo/1.1/docker-compose.yml"] != 1 || len(requests) != 2 {
		t.Fatalf("selection prefetched other candidates: %v", requests)
	}
	if _, err := service.GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID, UpdateVersion: "1.3"}); err == nil {
		t.Fatal("ignored target was accepted")
	}
	if len(requests) != 2 {
		t.Fatal("invalid target triggered a template request")
	}
}

func TestUpgradeComposeFetchFailurePreservesInstanceAndCache(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	t.Cleanup(server.Close)
	db, _, install, details := composeUpgradeDB(t, server.URL)
	if _, err := NewIAppInstalledService().GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID}); err == nil {
		t.Fatal("failed target template load was accepted")
	}
	var stored model.AppInstall
	if err := db.First(&stored, install.ID).Error; err != nil || stored.DockerCompose != install.DockerCompose || stored.Status != install.Status || stored.Version != install.Version {
		t.Fatalf("preview modified installed instance: %+v, %v", stored, err)
	}
	var detail model.AppDetail
	if err := db.First(&detail, details[3].ID).Error; err != nil || detail.DockerCompose != "" {
		t.Fatalf("failed response cached a template: %+v, %v", detail, err)
	}
}

func TestUpgradePrepareComposeFailureDoesNotCutover(t *testing.T) {
	for _, failure := range []string{"package download", "invalid package template"} {
		t.Run(failure, func(t *testing.T) {
			archive := appCacheTestArchive(t, "demo/1.2/docker-compose.yml", "services: []")
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if failure == "package download" {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				_, _ = w.Write(archive)
			}))
			t.Cleanup(server.Close)
			db, _, install, details := composeUpgradeDB(t, server.URL)
			upgrade := &appUpgradeContext{original: install, detail: details[3]}
			if err := upgrade.prepare(&task.Task{Logger: global.LOG}); err == nil {
				t.Fatal("invalid upgrade resources passed prepare")
			}
			if upgrade.stopAttempted || upgrade.downAttempted || upgrade.stageDir != "" {
				t.Fatal("failed template preparation reached live cutover")
			}
			var stored model.AppInstall
			if err := db.First(&stored, install.ID).Error; err != nil || stored.DockerCompose != install.DockerCompose || stored.Env != install.Env || stored.Version != install.Version || stored.Status != install.Status {
				t.Fatalf("failed prepare modified the instance: %+v, %v", stored, err)
			}
		})
	}
}

func TestOfflineUpgradePrepareValidatesPackageEvenWithCachedTemplate(t *testing.T) {
	_, app, install, details := composeUpgradeDB(t, "")
	install.App.Resource = constant.AppResourceCustom
	target := details[0]
	target.DockerCompose = composeUpgradeCurrent
	dir := filepath.Join(install.App.GetAppResourcePath(), target.Version)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "docker-compose.yml")
	upgrade := &appUpgradeContext{original: install, detail: target}
	err := upgrade.prepare(&task.Task{Logger: global.LOG})
	var missing *os.PathError
	if !errors.As(err, &missing) || missing.Path != file || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty directory for %s was accepted as the offline package: %v", app.Key, err)
	}
	appCacheTestWrite(t, file, "services: []")
	err = upgrade.prepare(&task.Task{Logger: global.LOG})
	var failure buserr.BusinessError
	if !errors.As(err, &failure) || failure.Msg != "ErrGetCompose" || upgrade.stopAttempted || upgrade.stageDir != "" {
		t.Fatalf("broken package was accepted or touched the instance: %v", err)
	}
}

func TestExplicitConfigComposeDetectsCustomAndReusesCurrentCache(t *testing.T) {
	for _, tc := range []struct {
		name    string
		custom  bool
		failure bool
	}{
		{name: "original"},
		{name: "custom", custom: true},
		{name: "fetch failure", failure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Path != "/demo/1.0/docker-compose.yml" {
					t.Errorf("configuration loaded a different version: %s", r.URL)
				}
				if tc.failure {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				_, _ = io.WriteString(w, "services:\n  source:\n    image: demo:1.0\n")
			}))
			t.Cleanup(server.Close)
			db, _, install, _ := composeUpgradeDB(t, server.URL)
			if tc.custom {
				install.DockerCompose = strings.Replace(install.DockerCompose, "image: demo:1.0", "image: demo:1.0\n    environment:\n      USER_SETTING: preserve", 1)
				if err := db.Omit(clause.Associations).Save(&install).Error; err != nil {
					t.Fatal(err)
				}
			}
			if isEditCompose(install) || calls != 0 {
				t.Fatal("list-time custom check fetched a missing template")
			}
			result, err := NewIAppInstalledService().GetParams(install.ID)
			if tc.failure {
				if err == nil || result != nil {
					t.Fatal("failed current-template load was treated as an unedited configuration")
				}
				return
			}
			if err != nil || result.RawCompose == "" || result.IsEdit != tc.custom || result.DockerCompose != install.DockerCompose {
				t.Fatalf("explicit custom state = %+v, %v; want custom=%v", result, err, tc.custom)
			}
			if _, err := NewIAppInstalledService().GetParams(install.ID); err != nil || calls != 1 {
				t.Fatalf("configuration cache was not reused: calls=%d, %v", calls, err)
			}
			if isEditCompose(install) != tc.custom || calls != 1 {
				t.Fatal("cached list-time comparison changed custom state or made network requests")
			}
		})
	}
}

func TestRemovedCurrentComposeDoesNotBlockUpgrade(t *testing.T) {
	for _, custom := range []bool{false, true} {
		t.Run(fmt.Sprintf("custom=%v", custom), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/demo/1.0/docker-compose.yml" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				version := strings.Split(r.URL.Path, "/")[2]
				_, _ = fmt.Fprintf(w, "services:\n  source:\n    image: demo:%s\n", version)
			}))
			t.Cleanup(server.Close)
			db, _, install, details := composeUpgradeDB(t, server.URL)
			if err := db.Model(&details[1]).UpdateColumn("status", constant.AppTakeDown).Error; err != nil {
				t.Fatal(err)
			}
			if custom {
				install.DockerCompose += "    environment:\n      USER_SETTING: preserve\n"
				if err := db.Omit(clause.Associations).Save(&install).Error; err != nil {
					t.Fatal(err)
				}
			}
			service := NewIAppInstalledService()
			config, err := service.GetParams(install.ID)
			if err != nil || config.RawCompose != install.DockerCompose || config.DockerCompose != install.DockerCompose || !config.IsEdit {
				t.Fatalf("removed template must preserve the instance and warn about custom configuration: %+v, %v", config, err)
			}
			preview, err := service.GetUpgradePreview(install.ID)
			if err != nil || !preview.CurrentTemplateUnavailable || !preview.IsEdit || preview.DockerCompose != install.DockerCompose {
				t.Fatalf("removed current template was not identified in upgrade preview: %+v, %v", preview, err)
			}
			var current model.AppDetail
			if err := db.First(&current, details[1].ID).Error; err != nil || current.DockerCompose != "" {
				t.Fatalf("instance Compose was cached as the official template: %+v, %v", current, err)
			}
			noCompose := false
			versions, err := service.GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID, LoadCompose: &noCompose})
			if err != nil || len(versions) != 2 {
				t.Fatalf("removed current version blocked available versions: %+v, %v", versions, err)
			}
			for _, version := range versions {
				previews, err := service.GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID, UpdateVersion: version.Version})
				if err != nil {
					t.Fatal(err)
				}
				for _, preview := range previews {
					if preview.Version == version.Version && !strings.Contains(preview.DockerCompose, "demo:"+version.Version) {
						t.Fatalf("upgrade did not use the selected new template: %+v", preview)
					}
				}
			}
			var stored model.AppInstall
			if err := db.First(&stored, install.ID).Error; err != nil || stored.DockerCompose != install.DockerCompose || stored.Version != install.Version || stored.Status != install.Status {
				t.Fatalf("upgrade preview modified the running instance: %+v, %v", stored, err)
			}
		})
	}
}

func TestRemovedCurrentComposeRejectsInvalidInstanceCompose(t *testing.T) {
	for _, compose := range []string{"", "services: []", "services: ["} {
		t.Run(compose, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)
			}))
			t.Cleanup(server.Close)
			db, _, install, _ := composeUpgradeDB(t, server.URL)
			if err := db.Model(&install).UpdateColumn("docker_compose", compose).Error; err != nil {
				t.Fatal(err)
			}
			if config, err := NewIAppInstalledService().GetParams(install.ID); err == nil || config != nil {
				t.Fatalf("invalid instance Compose was accepted: %+v, %v", config, err)
			}
		})
	}
}

func TestOfflineUpgradePreviewWithMissingCurrentDetail(t *testing.T) {
	const currentVersion = "1.31.1.1-2-4-noble"
	const targetVersion = "1.31.9.1-2-1-noble"
	const template = "services:\n  openresty:\n    image: 1panel/openresty:%s\n    network_mode: host\n"
	db := iconSyncDB(t)
	if err := db.AutoMigrate(&model.AppIgnoreUpgrade{}); err != nil {
		t.Fatal(err)
	}
	app := model.App{Key: constant.AppOpenresty, Name: "OpenResty", Resource: constant.AppResourceCustom, CrossVersionUpdate: true}
	if err := db.Create(&app).Error; err != nil {
		t.Fatal(err)
	}
	current := model.AppDetail{AppId: app.ID, Version: currentVersion, Status: constant.AppNormal, Params: "{}", DockerCompose: fmt.Sprintf(template, currentVersion)}
	current.ID = 622
	target := model.AppDetail{AppId: app.ID, Version: targetVersion, Status: constant.AppNormal, Params: "{}", DockerCompose: fmt.Sprintf(template, targetVersion)}
	for _, detail := range []*model.AppDetail{&current, &target} {
		if err := db.Create(detail).Error; err != nil {
			t.Fatal(err)
		}
	}
	install := model.AppInstall{
		AppId: app.ID, AppDetailId: current.ID, Version: currentVersion, Name: "openresty", ServiceName: "openresty",
		ContainerName: "openresty", Env: `{"CONTAINER_NAME":"openresty"}`, Status: constant.StatusRunning,
		DockerCompose: current.DockerCompose + "    environment:\n      CUSTOM_SETTING: original\n",
	}
	if err := db.Omit(clause.Associations).Create(&install).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&current).Error; err != nil {
		t.Fatal(err)
	}
	service := NewIAppInstalledService()
	noCompose := false
	versions, err := service.GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID, LoadCompose: &noCompose})
	if err != nil || len(versions) != 1 || versions[0].DetailId != target.ID {
		t.Fatalf("available versions = %+v, %v", versions, err)
	}
	config, err := service.GetUpgradePreview(install.ID)
	if err != nil || !config.IsEdit || !config.CurrentTemplateUnavailable || config.DockerCompose != install.DockerCompose || config.RawCompose != install.DockerCompose {
		t.Fatalf("current upgrade preview = %+v, %v", config, err)
	}
	versions, err = service.GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID, UpdateVersion: targetVersion})
	if err != nil || len(versions) != 1 || !strings.Contains(versions[0].DockerCompose, "1panel/openresty:"+targetVersion) {
		t.Fatalf("target preview = %+v, %v", versions, err)
	}
	var businessErr buserr.BusinessError
	if edit, err := service.GetParams(install.ID); edit != nil || !errors.As(err, &businessErr) || businessErr.Msg != "ErrInstalledVersionDetailMissing" {
		t.Fatalf("missing editable form = %+v, %v", edit, err)
	}
	var stored model.AppInstall
	if err := db.First(&stored, install.ID).Error; err != nil || stored.Version != currentVersion || stored.AppDetailId != current.ID || stored.DockerCompose != install.DockerCompose || stored.Env != install.Env || stored.Status != install.Status {
		t.Fatalf("preview changed instance = %+v, %v", stored, err)
	}
	if err := db.First(&model.AppDetail{}, current.ID).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("old detail was recreated: %v", err)
	}
	if err := db.Model(&target).UpdateColumn("docker_compose", "services: []").Error; err != nil {
		t.Fatal(err)
	}
	if _, err = service.GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID, UpdateVersion: targetVersion}); err == nil {
		t.Fatal("invalid target template did not block the preview")
	}
	if err := db.Model(&target).UpdateColumn("docker_compose", target.DockerCompose).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ field, value string }{
		{"env", ""}, {"env", "null"}, {"env", `{"HOST_IP":false}`}, {"docker_compose", "services: []"},
		{"docker_compose", "services: {openresty: {image: openresty, deploy: false}}"},
		{"docker_compose", "services: {openresty: {image: openresty, deploy: {resources: []}}}"},
	} {
		fields := map[string]interface{}{"env": stored.Env, "docker_compose": stored.DockerCompose}
		fields[tc.field] = tc.value
		if err := db.Model(&install).UpdateColumns(fields).Error; err != nil {
			t.Fatal(err)
		}
		if config, err := service.GetUpgradePreview(install.ID); err == nil || config != nil {
			t.Fatalf("accepted invalid %s %q", tc.field, tc.value)
		}
		if _, err := service.GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID, UpdateVersion: targetVersion}); err == nil {
			t.Fatalf("target preview accepted invalid %s %q", tc.field, tc.value)
		}
		if tc.field == "env" {
			candidate := stored
			candidate.Env = tc.value
			if _, err := renderUpgradeEnv(&candidate, nil, target.Params); err == nil {
				t.Fatalf("upgrade preparation accepted invalid env %q", tc.value)
			}
		}
	}
	if err := db.Migrator().DropTable(&model.AppDetail{}); err != nil {
		t.Fatal(err)
	}
	if config, err := service.GetUpgradePreview(install.ID); config != nil || err == nil || !strings.Contains(err.Error(), "app_details") {
		t.Fatalf("failed detail lookup was treated as missing = %+v, %v", config, err)
	}
}

func TestOfflineUpgradePreviewRetiredLocalTemplate(t *testing.T) {
	db, app, install, details := composeUpgradeDB(t, "")
	if err := db.Model(&app).UpdateColumn("resource", constant.AppResourceCustom).Error; err != nil {
		t.Fatal(err)
	}
	app.Resource = constant.AppResourceCustom
	service := NewIAppInstalledService()
	current := details[1]
	if preview, err := service.GetUpgradePreview(install.ID); preview != nil || err == nil {
		t.Fatal("missing file for an active version was treated as removed")
	}
	if err := db.Model(&current).UpdateColumn("status", constant.AppTakeDown).Error; err != nil {
		t.Fatal(err)
	}
	preview, err := service.GetUpgradePreview(install.ID)
	if err != nil || !preview.CurrentTemplateUnavailable || !preview.IsEdit || preview.RawCompose != install.DockerCompose {
		t.Fatalf("missing retired template = %+v, %v", preview, err)
	}
	appCacheTestWrite(t, filepath.Join(app.GetAppResourcePath(), current.Version), "not a directory")
	if preview, err := service.GetUpgradePreview(install.ID); preview != nil || err == nil {
		t.Fatal("ordinary file read error was treated as a retired template")
	}
	if err := db.Model(&current).UpdateColumn("docker_compose", install.DockerCompose).Error; err != nil {
		t.Fatal(err)
	}
	if preview, err := service.GetUpgradePreview(install.ID); err != nil || preview.CurrentTemplateUnavailable || preview.IsEdit {
		t.Fatalf("cached retired template = %+v, %v", preview, err)
	}
}

func TestUpgradePreviewIdentifiesClusterAppForResponseFilter(t *testing.T) {
	db, app, install, details := composeUpgradeDB(t, "")
	if err := db.Model(&app).UpdateColumn("key", constant.AppRedisCluster).Error; err != nil {
		t.Fatal(err)
	}
	current := details[1]
	if err := db.Model(&current).UpdateColumn("docker_compose", install.DockerCompose).Error; err != nil {
		t.Fatal(err)
	}
	service := NewIAppInstalledService()
	for _, removed := range []bool{false, true} {
		if removed {
			if err := db.Delete(&current).Error; err != nil {
				t.Fatal(err)
			}
		}
		preview, err := service.GetUpgradePreview(install.ID)
		if err != nil || preview.AppKey != constant.AppRedisCluster || preview.CurrentTemplateUnavailable != removed {
			t.Fatalf("missing app identity for cluster response filter (removed=%v): %+v, %v", removed, preview, err)
		}
	}
}

func TestInstallTargetWithdrawnWhileWritingReference(t *testing.T) {
	for _, create := range []bool{true, false} {
		t.Run(fmt.Sprintf("create=%v", create), func(t *testing.T) {
			db, _, original, details := composeUpgradeDB(t, "")
			target := details[3]
			candidate := original
			candidate.AppDetailId, candidate.Version = target.ID, target.Version
			persist := appInstallRepo.SaveUpgrade
			if create {
				candidate.ID = 0
				candidate.Name = "second-install"
				persist = appInstallRepo.Create
			}
			if err := db.Exec("PRAGMA journal_mode=WAL").Error; err != nil {
				t.Fatal(err)
			}
			checked, resume := make(chan struct{}), make(chan struct{})
			var once sync.Once
			err := db.Callback().Query().After("gorm:query").Register("pause_after_target_check", func(tx *gorm.DB) {
				if tx.Statement.Table == "app_details" {
					once.Do(func() {
						close(checked)
						<-resume
					})
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			result := make(chan error, 1)
			go func() { result <- persist(context.Background(), &candidate) }()
			select {
			case <-checked:
			case err := <-result:
				close(resume)
				t.Fatalf("persist finished without checking the target: %v", err)
			case <-time.After(5 * time.Second):
				close(resume)
				t.Fatal("target check was not reached")
			}
			// The sync can remove this version because no committed instance uses it yet.
			err = db.Delete(&target).Error
			close(resume)
			if err != nil {
				t.Fatal(err)
			}
			if err := <-result; err == nil {
				t.Fatal("committed a reference using the snapshot from before sync")
			}
			var unavailable buserr.BusinessError
			if err := AppVersionUnavailableError(persist(context.Background(), &candidate)); !errors.As(err, &unavailable) || unavailable.Msg != "ErrAppVersionUnavailable" {
				t.Fatalf("retry with removed version = %v", err)
			}
			var installs []model.AppInstall
			if err := db.Find(&installs).Error; err != nil || len(installs) != 1 || installs[0].AppDetailId != original.AppDetailId || installs[0].Version != original.Version {
				t.Fatalf("failed reference write changed the installations: %+v, %v", installs, err)
			}
			// After republishing an available version, the same entry point can commit.
			if err := db.Create(&target).Error; err != nil {
				t.Fatal(err)
			}
			if err := persist(context.Background(), &candidate); err != nil {
				t.Fatal(err)
			}
			var saved model.AppInstall
			if err := db.First(&saved, candidate.ID).Error; err != nil || saved.AppDetailId != target.ID || saved.Version != target.Version {
				t.Fatalf("available version was not persisted: %+v, %v", saved, err)
			}
		})
	}
}

func TestVllmManagedComposeDoesNotRequireOfficialTemplate(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)
	db, app, install, _ := composeUpgradeDB(t, server.URL)
	if err := db.Model(&app).UpdateColumn("key", vllmAppKeyForUpgrade).Error; err != nil {
		t.Fatal(err)
	}
	install.DockerCompose = strings.Replace(install.DockerCompose, "image: demo:1.0", "image: demo:1.0\n    command: [--managed-user-option]", 1)
	if err := db.Omit(clause.Associations).Save(&install).Error; err != nil {
		t.Fatal(err)
	}
	service := NewIAppInstalledService()
	config, err := service.GetParams(install.ID)
	if err != nil || config.RawCompose != install.DockerCompose || config.DockerCompose != install.DockerCompose || config.IsEdit {
		t.Fatalf("managed configuration lost the instance template: %+v, %v", config, err)
	}
	preview, err := service.GetUpgradePreview(install.ID)
	if err != nil || preview.IsEdit || preview.CurrentTemplateUnavailable || preview.RawCompose != install.DockerCompose {
		t.Fatalf("managed upgrade preview lost the instance template: %+v, %v", preview, err)
	}
	versions, err := service.GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID})
	if err != nil || len(versions) != 2 || versions[0].DockerCompose != install.DockerCompose {
		t.Fatalf("managed upgrade preview lost the instance template: %+v, %v", versions, err)
	}
	if calls.Load() != 0 {
		t.Fatalf("managed template attempted %d official resource requests", calls.Load())
	}
}

func TestUpgradeComposeWithoutInstalledServiceIsRejected(t *testing.T) {
	db, _, install, details := composeUpgradeDB(t, "http://127.0.0.1:1")
	// A multi-service template whose service keys do not include the install's service name.
	template := "services:\n  signer:\n    image: signer:1.0\n  sign-proxy:\n    image: sign-proxy:1.0\n"
	if err := db.Model(&details[1]).UpdateColumn("docker_compose", template).Error; err != nil {
		t.Fatal(err)
	}
	if isEditCompose(install) {
		t.Fatal("a template without the installed service was reported as edited")
	}
	for _, compose := range []string{template, "services: []"} {
		if _, err := handleUpgradeCompose(install, model.AppDetail{DockerCompose: compose}); err == nil {
			t.Fatalf("template %q was accepted", compose)
		}
	}
}
