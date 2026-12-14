package router

import (
	v2 "github.com/1Panel-dev/1Panel/agent/app/api/v2"
	"github.com/gin-gonic/gin"
)

type AppRouter struct {
	syncCustomStore func(string) (bool, error)
}

func (a *AppRouter) InitRouter(Router *gin.RouterGroup) {
	appRouter := Router.Group("apps")

	baseApi := v2.ApiGroupApp.BaseApi
	{
		appRouter.POST("/sync/remote", baseApi.SyncApp)
		appRouter.POST("/sync/store", baseApi.SyncAppStore(a.syncCustomStore))
		appRouter.POST("/sync/local", baseApi.SyncLocalApp)
		appRouter.GET("/checkupdate", baseApi.GetAppListUpdate)
		appRouter.POST("/search", baseApi.SearchApp)
		appRouter.GET("/:key", baseApi.GetApp)
		appRouter.GET("/detail/:appId/:version/:type", baseApi.GetAppDetail)
		appRouter.GET("/detail/node/:appKey/:version", baseApi.GetAppDetailForNode)
		appRouter.GET("/details/:id", baseApi.GetAppDetailByID)
		appRouter.POST("/install", baseApi.InstallApp)
		appRouter.GET("/tags", baseApi.GetAppTags)
		appRouter.GET("/icon/:key", baseApi.GetAppIcon)

		appRouter.POST("/installed/check", baseApi.CheckAppInstalled)
		appRouter.POST("/installed/loadport", baseApi.LoadPort)
		appRouter.POST("/installed/conninfo", baseApi.LoadConnInfo)
		appRouter.GET("/installed/delete/check/:appInstallId", baseApi.DeleteCheck)
		appRouter.POST("/installed/search", baseApi.SearchAppInstalled)
		appRouter.GET("/installed/list", baseApi.ListAppInstalled)
		appRouter.POST("/installed/op", baseApi.OperateInstalled)
		appRouter.POST("/installed/sync", baseApi.SyncInstalled)
		appRouter.POST("/installed/port/change", baseApi.ChangeAppPort)
		appRouter.GET("/services/:key", baseApi.GetServices)
		appRouter.POST("/installed/conf", baseApi.GetDefaultConfig)
		appRouter.GET("/installed/params/:appInstallId", baseApi.GetParams)
		appRouter.POST("/installed/params/update", baseApi.UpdateInstalled)
		appRouter.POST("/installed/update/versions", baseApi.GetUpdateVersions)
		appRouter.POST("/installed/config/update", baseApi.UpdateAppConfig)
		appRouter.POST("/installed/sort/update", baseApi.UpdateAppInstallSort)
		appRouter.GET("/installed/info/:appInstallId", baseApi.GetAppInstallInfo)

		appRouter.POST("/installed/ignore", baseApi.IgnoreAppUpgrade)
		appRouter.GET("/ignored/detail", baseApi.ListAppIgnored)
		appRouter.POST("/ignored/cancel", baseApi.CancelIgnoreAppUpgrade)
	}
}
