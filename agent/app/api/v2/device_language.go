package v2

import (
	"net/http"

	"github.com/1Panel-dev/1Panel/agent/app/api/v2/helper"
	"github.com/1Panel-dev/1Panel/agent/utils/locale"
	"github.com/gin-gonic/gin"
)

const languageCommandHeader = "X-Panel-Language-Command"

func (b *BaseApi) LoadDeviceLanguage(c *gin.Context) {
	info, err := locale.Load()
	if err != nil {
		helper.InternalServer(c, err)
		return
	}
	info.CanExecute = c.GetHeader(languageCommandHeader) == "1"
	helper.SuccessWithData(c, info)
}

func (b *BaseApi) LoadDeviceLanguageOptions(c *gin.Context) {
	helper.SuccessWithData(c, locale.Options())
}

// @Router /toolbox/device/language/switch [post]
// @x-panel-log {"bodyKeys":["value"],"paramKeys":[],"BeforeFunctions":[],"formatZH":"切换服务器语言 [value]","formatEN":"Switch server language to [value]"}
func (b *BaseApi) SwitchDeviceLanguage(c *gin.Context) { applyLanguage(c, "switch") }

// @Router /toolbox/device/language/install [post]
// @x-panel-log {"bodyKeys":["value"],"paramKeys":[],"BeforeFunctions":[],"formatZH":"安装服务器语言 [value]","formatEN":"Install server language [value]"}
func (b *BaseApi) InstallDeviceLanguage(c *gin.Context) { applyLanguage(c, "install") }

// @Router /toolbox/device/language/command [post]
// @x-panel-log {"bodyKeys":[],"paramKeys":[],"BeforeFunctions":[],"formatZH":"执行自定义语言安装命令","formatEN":"Run custom locale installation command"}
func (b *BaseApi) RunLanguageCommand(c *gin.Context) {
	if c.GetHeader(languageCommandHeader) != "1" {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	applyLanguage(c, "command")
}

func applyLanguage(c *gin.Context, action string) {
	var req struct {
		Value string `json:"value" validate:"required,max=4096"`
	}
	if err := helper.CheckBindAndValidate(&req, c); err != nil {
		return
	}
	output, err := locale.Apply(action, req.Value)
	if err != nil {
		helper.InternalServer(c, err)
		return
	}
	helper.SuccessWithData(c, gin.H{"output": output})
}
