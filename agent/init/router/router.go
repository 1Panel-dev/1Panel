package router

import (
	"net/http"

	v2 "github.com/1Panel-dev/1Panel/agent/app/api/v2"
	"github.com/1Panel-dev/1Panel/agent/app/service"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/i18n"
	"github.com/1Panel-dev/1Panel/agent/middleware"
	rou "github.com/1Panel-dev/1Panel/agent/router"
	"github.com/1Panel-dev/1Panel/agent/utils/mcpapi"
	"github.com/gin-gonic/gin"
)

var (
	Router *gin.Engine
)

func Routers() *gin.Engine {
	if err := service.ConfigurePanelMCPTasks(); err != nil {
		panic(err)
	}
	Router = gin.New()
	Router.Use(gin.LoggerWithConfig(gin.LoggerConfig{Skip: skipLocalCheck}), gin.Recovery())
	Router.Use(i18n.UseI18n())
	Router.Use(middleware.MCPErrorMetadata())
	registerMCPRuntime(Router)

	PrivateGroup := Router.Group("/api/v2")
	if !global.IsMaster {
		PrivateGroup.Use(middleware.Certificate())
	}
	PrivateGroup.Use(middleware.OperationResolveMeta())
	PrivateGroup.Use(v2.PanelMCPTaskAccess())
	PrivateGroup.Use(v2.MCPBusinessDispatch())
	for _, router := range rou.RouterGroupApp {
		router.InitRouter(PrivateGroup)
	}
	PrivateGroup.GET("/health/check", v2.ApiGroupApp.BaseApi.CheckHealth)

	return Router
}

func skipLocalCheck(c *gin.Context) bool {
	return c.FullPath() == "/api/v2/internal/integrity/core" && c.Request.Method == http.MethodGet &&
		c.Writer.Status() == http.StatusOK && len(c.Errors) == 0 &&
		global.IsMaster && mcpapi.TrustedTransport(c.Request)
}
