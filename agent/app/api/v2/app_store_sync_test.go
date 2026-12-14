package v2

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/dto/response"
	"github.com/1Panel-dev/1Panel/agent/app/service"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/xpack"
	"github.com/1Panel-dev/1Panel/agent/utils/xpack/providers"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
	goi18n "github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
)

type storeSyncNode struct {
	providers.MultiNodeProvider
	pro bool
}

func (n storeSyncNode) IsXpack() bool { return n.pro }

type storeSyncService struct {
	service.IAppService
	update  response.AppUpdateRes
	checked bool
	started string
}

func (s *storeSyncService) GetAppUpdate() (*response.AppUpdateRes, error) {
	s.checked = true
	return &s.update, nil
}

func (s *storeSyncService) SyncAppListFromRemote(id string) error {
	s.started = id
	return nil
}

func TestAppStoreSyncUsesReceivingNode(t *testing.T) {
	oldBase, oldService, oldNode := global.CONF.Base, appService, xpack.MultiNodeProvider
	oldValid, oldI18n := global.VALID, global.I18n
	global.VALID = validator.New()
	global.I18n = goi18n.NewLocalizer(goi18n.NewBundle(language.English), "en")
	t.Cleanup(func() {
		global.CONF.Base, appService, xpack.MultiNodeProvider = oldBase, oldService, oldNode
		global.VALID, global.I18n = oldValid, oldI18n
	})
	for _, tc := range []struct {
		name                                         string
		enterprise, pro, offline, enabled, community bool
		customErr                                    error
		update                                       response.AppUpdateRes
		wantConfig, wantCheck, wantStart             bool
		wantCode                                     int
	}{
		{name: "master up to date", enterprise: true, wantConfig: true, wantCheck: true, wantCode: 200},
		{name: "child behind", pro: true, update: response.AppUpdateRes{CanUpdate: true}, wantConfig: true, wantCheck: true, wantStart: true, wantCode: 200},
		{name: "official sync in progress", community: true, update: response.AppUpdateRes{IsSyncing: true}, wantCheck: true, wantCode: 200},
		{name: "custom child", pro: true, enabled: true, wantConfig: true, wantCode: 200},
		{name: "custom sync in progress", pro: true, enabled: true, customErr: buserr.New("AppStoreIsSyncing"), wantConfig: true, wantCode: 200},
		{name: "unlicensed online node", enabled: true, wantCheck: true, wantCode: 200},
		{name: "offline custom", offline: true, enabled: true, wantConfig: true, wantCode: 200},
		{name: "offline missing repository", offline: true, wantConfig: true, wantCode: 500},
		{name: "offline missing extension", community: true, offline: true, wantCode: 500},
		{name: "offline enterprise official repository", enterprise: true, offline: true, wantConfig: true, wantCheck: true, wantCode: 200},
		{name: "config read failed", enterprise: true, customErr: errors.New("unavailable"), wantConfig: true, wantCode: 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			global.CONF.Base.IsOffline, global.CONF.Base.IsEnterprise = tc.offline, tc.enterprise
			xpack.MultiNodeProvider = storeSyncNode{pro: tc.pro}
			official := &storeSyncService{update: tc.update}
			appService = official
			taskID := uuid.NewString()
			gotConfig := false
			custom := func(id string) (bool, error) {
				if id != taskID {
					t.Fatalf("custom task ID = %q", id)
				}
				gotConfig = true
				return tc.enabled, tc.customErr
			}
			if tc.community {
				custom = nil
			}
			r := gin.New()
			r.POST("/apps/sync/store", ApiGroupApp.SyncAppStore(custom))
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/apps/sync/store", strings.NewReader(`{"taskID":"`+taskID+`"}`)))
			var res dto.Response
			if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			if res.Code != tc.wantCode || gotConfig != tc.wantConfig || official.checked != tc.wantCheck || (official.started == taskID) != tc.wantStart {
				t.Fatalf("code=%d, custom=%v, official check=%v, started=%q", res.Code, gotConfig, official.checked, official.started)
			}
		})
	}
}
