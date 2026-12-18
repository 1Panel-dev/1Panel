package v2

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestNetworkDiagnosticStream(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ping"), []byte("#!/bin/sh\necho 'test reply'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	for _, accept := range []string{"text/event-stream", "application/json"} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest("POST", "/toolbox/network/check", strings.NewReader(`{"type":"ping","count":1,"target":"localhost"}`))
		c.Request.Header.Set("Accept", accept)
		new(BaseApi).CheckNetwork(c)
		body := recorder.Body.String()
		if !strings.HasPrefix(recorder.Header().Get("Content-Type"), accept) || !strings.Contains(body, "test reply") {
			t.Fatal(body)
		}
		if accept == "text/event-stream" {
			first := strings.Index(body, `data:{"chunk":`)
			if !recorder.Flushed || first < 0 || strings.Index(body, `data:{"result":`) <= first {
				t.Fatal(body)
			}
		} else if !strings.Contains(body, `"code":200`) {
			t.Fatal(body)
		}
	}
}
