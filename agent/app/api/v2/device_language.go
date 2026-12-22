package v2

import (
	"errors"
	"net/http"

	"github.com/1Panel-dev/1Panel/agent/app/api/v2/helper"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/locale"
	"github.com/gin-gonic/gin"
)

func (b *BaseApi) LoadDeviceLanguage(c *gin.Context) {
	info, err := locale.Load()
	if err != nil {
		languageError(c, err)
		return
	}

	helper.SuccessWithData(c, info)
}

func (b *BaseApi) LoadDeviceLanguageOptions(c *gin.Context) {
	options, err := locale.Options()
	if err != nil {
		languageError(c, err)
		return
	}
	helper.SuccessWithData(c, options)
}

// @Router /toolbox/device/language/switch [post]
// @x-panel-log {"bodyKeys":["value"],"paramKeys":[],"BeforeFunctions":[],"formatZH":"切换服务器语言 [value]","formatEN":"Switch server language to [value]"}
func (b *BaseApi) SwitchDeviceLanguage(c *gin.Context) { applyLanguage(c, "switch") }

// @Router /toolbox/device/language/install [post]
// @x-panel-log {"bodyKeys":["value"],"paramKeys":[],"BeforeFunctions":[],"formatZH":"安装服务器语言 [value]","formatEN":"Install server language [value]"}
func (b *BaseApi) InstallDeviceLanguage(c *gin.Context) { applyLanguage(c, "install") }

func applyLanguage(c *gin.Context, action string) {
	if global.CONF.Base.IsDemo {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	var req struct {
		Confirmed map[string]string `json:"confirmedOverrides" validate:"max=4"`
		Value     string            `json:"value" validate:"required,max=96"`
	}
	if err := helper.CheckBindAndValidate(&req, c); err != nil {
		return
	}
	err := locale.Apply(action, req.Value, req.Confirmed)
	if err != nil {
		languageError(c, err)
		return
	}
	helper.Success(c)
}

func languageError(c *gin.Context, err error) {
	code, key := http.StatusInternalServerError, "ErrLocaleOperation"
	switch {
	case errors.Is(err, locale.ErrRollback):
		key = "ErrLocaleReview"
	case errors.Is(err, locale.ErrTransaction):
		code, key = http.StatusConflict, "ErrLocaleTransaction"
	case errors.Is(err, locale.ErrBusy):
		code, key = http.StatusConflict, "ErrLocaleBusy"
	case errors.Is(err, locale.ErrConflict):
		code, key = http.StatusConflict, "ErrLocaleConflict"
	case errors.Is(err, locale.ErrInvalid):
		code, key = http.StatusBadRequest, "ErrLocaleInvalid"
	}
	helper.ErrorWithDetail(c, code, key, err)
}
