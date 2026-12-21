package middleware

import (
	"bytes"
	"io"
	"net/http"
	"path"

	"github.com/gin-gonic/gin"
)

// Limit both fixed-length and streamed requests before the audit logger buffers them.
func LimitLanguageBody(c *gin.Context) {
	if c.Request.Method != http.MethodPost {
		return
	}
	switch path.Clean(c.Request.URL.Path) {
	case "/api/v2/toolbox/device/language/install", "/api/v2/toolbox/device/language/switch":
	default:
		return
	}
	const limit = 4096
	if c.Request.ContentLength > limit {
		c.AbortWithStatus(http.StatusRequestEntityTooLarge)
		return
	}
	data, err := io.ReadAll(io.LimitReader(c.Request.Body, limit+1))
	if err != nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	if len(data) > limit {
		c.AbortWithStatus(http.StatusRequestEntityTooLarge)
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(data))
}
