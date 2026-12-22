package v2

import (
	"net/http"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/api/v2/helper"
	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/service"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/gin-gonic/gin"
)

// @Tags Toolbox
// @Summary Run a network diagnostic on the current node
// @Accept json
// @Param request body dto.NetworkCheck true "Network check"
// @Success 200 {object} dto.NetworkResult
// @Security ApiKeyAuth
// @Security Timestamp
// @Router /toolbox/network/check [post]
func (b *BaseApi) CheckNetwork(c *gin.Context) {
	var req dto.NetworkCheck
	if err := c.ShouldBindJSON(&req); err != nil {
		helper.BadRequest(c, err)
		return
	}
	if err := service.ValidateNetworkCheck(req); err != nil {
		helper.BadRequest(c, err)
		return
	}
	stream := (req.Type == "ping" || req.Type == "traceroute") && strings.Contains(c.GetHeader("Accept"), "text/event-stream")
	var emit func(string)
	if stream {
		c.Header("Cache-Control", "no-cache")
		c.Header("X-Accel-Buffering", "no")
		emit = func(chunk string) {
			c.SSEvent("message", gin.H{"chunk": chunk})
			c.Writer.Flush()
		}
	}
	result, err := service.CheckNetwork(c.Request.Context(), req, emit)
	if err != nil {
		if e, ok := err.(buserr.BusinessError); ok {
			code := http.StatusUnprocessableEntity
			if e.Msg == "ErrDiagnosticBusy" {
				code = http.StatusTooManyRequests
			}
			helper.ErrorWithBusinessCode(c, code, e.Msg, "ErrDiagnosticFailed", err)
			return
		}
		helper.InternalServer(c, err)
		return
	}
	if stream {
		// Older clients expect the complete output in the final event.
		if c.GetHeader("X-Network-Stream") == "delta" {
			result.Output = ""
		}
		c.SSEvent("message", gin.H{"result": result})
		c.Writer.Flush()
		return
	}
	helper.SuccessWithData(c, result)
}
