package service

import (
	"errors"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/gin-gonic/gin"
)

func TestWithdrawnAppVersionCannotBeSelectedOrSubmitted(t *testing.T) {
	db, app, install, details := composeUpgradeDB(t, "")
	removed := details[3]
	if err := db.Model(&removed).UpdateColumn("status", constant.AppTakeDown).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}); err != nil {
		t.Fatal(err)
	}
	oldTaskDB := global.TaskDB
	global.TaskDB = db
	t.Cleanup(func() { global.TaskDB = oldTaskDB })
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("GET", "/", nil)
	store := AppService{}
	catalog, err := store.GetApp(ctx, app.Key)
	if err != nil || slices.Contains(catalog.Versions, removed.Version) || !slices.Contains(catalog.Versions, details[0].Version) {
		t.Fatalf("unexpected install options: %+v, %v", catalog, err)
	}
	loadCompose := false
	versions, err := NewIAppInstalledService().GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID, LoadCompose: &loadCompose})
	if err != nil || len(versions) != 1 || versions[0].DetailId != details[0].ID {
		t.Fatalf("unexpected upgrade options: %+v, %v", versions, err)
	}
	unavailable := func(err error) {
		t.Helper()
		var failure buserr.BusinessError
		if !errors.As(err, &failure) || failure.Msg != "ErrAppVersionUnavailable" {
			t.Fatalf("expected an unavailable target error, got %v", err)
		}
	}
	_, err = store.Install(request.AppInstallCreate{AppDetailId: removed.ID}, false)
	unavailable(err)
	unavailable(upgradeInstall(request.AppInstallUpgrade{InstallID: install.ID, DetailID: removed.ID}))
	foreign := model.AppDetail{AppId: app.ID + 1, Status: constant.AppNormal, Version: removed.Version}
	if err := db.Create(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	unavailable(upgradeInstall(request.AppInstallUpgrade{InstallID: install.ID, DetailID: foreign.ID}))

	if err := db.Model(&details[0]).UpdateColumn("status", constant.AppTakeDown).Error; err != nil {
		t.Fatal(err)
	}
	_, err = NewIAppInstalledService().GetUpdateVersions(request.AppUpdateVersion{AppInstallID: install.ID, UpdateVersion: removed.Version})
	unavailable(err)
	if err := db.Model(&app).UpdateColumn("status", constant.AppTakeDown).Error; err != nil {
		t.Fatal(err)
	}
	page, err := store.PageApp(ctx, request.AppSearch{PageInfo: dto.PageInfo{Page: 1, PageSize: 10}})
	if err != nil || page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("withdrawn application is still visible: %+v, %v", page, err)
	}
}
