package service

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/re"
	"github.com/subosito/gotenv"
)

func TestValidNginxBuildMirror(t *testing.T) {
	for _, mirror := range []string{
		"http://archive.ubuntu.com/ubuntu/", "https://mirror.lan:8443/apt/ubuntu-ports",
		"http://[fd00::1]:8080/ubuntu/", "http://mirror",
	} {
		if !validNginxBuildMirror(mirror) {
			t.Errorf("rejected valid mirror %q", mirror)
		}
	}
	for _, mirror := range []string{
		"", "mirror.example/ubuntu", "file:///repo", "https:///ubuntu", "http://:8080/",
		"http://mirror:65536/", "http://mirror:0", "http://user:pass@mirror/ubuntu",
		"http://mirror:80:80/", "http://[bad-address]/", "https://mirror/%xx",
		"https://mirror/ubuntu?token=value", "https://mirror/#fragment", "http://mirror/a b",
		"http://mirror/\nOTHER=value", "https://mirror/$NAME", "https://mirror/a|b",
	} {
		if validNginxBuildMirror(mirror) {
			t.Errorf("accepted invalid mirror %q", mirror)
		}
	}
}

func TestOpenRestyUpgradeReusesDynamicBuildMirror(t *testing.T) {
	re.Init()
	db := appCacheTestDB(t)
	// Only Docker is simulated. Run the normal module build and upgrade preparation.
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("API-Version", "1.47")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Id":"sha256:test","Architecture":"arm64"}`))
	}))
	defer engine.Close()
	if err := db.Create(&model.Setting{Key: "DockerSockPath", Value: "tcp://" + engine.Listener.Addr().String()}).Error; err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	argsPath := filepath.Join(bin, "args")
	t.Setenv("DOCKER_BUILD_ARGS", argsPath)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	fakeDocker := `#!/bin/sh
set -eu
case "$1" in
    image) echo 'sha256:test arm64' ;;
    build)
        if [ "${FAIL_MIRROR_BUILD:-}" = "1" ]; then exit 1; fi
        printf '%s\n' "$@" > "$DOCKER_BUILD_ARGS" ;;
    cp) echo module > "$3/ngx_test.so" ;;
    create|run|rm) ;;
    *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(fakeDocker), 0755); err != nil {
		t.Fatal(err)
	}

	install := newBrotliStateInstall(t, "")
	install.Version = "1.31.8.1"
	install.ServiceName = "openresty"
	install.Env = `{"CONTAINER_PACKAGE_URL":"http://archive.ubuntu.com/ubuntu/"}`
	install.DockerCompose = "services:\n  openresty:\n    image: 1panel/openresty:1.31.8.1\n"
	appCacheTestWrite(t, install.GetEnvPath(), "CONTAINER_PACKAGE_URL=http://archive.ubuntu.com/ubuntu/\nWEBSITE_DIR=/www\nKEEP='007'\n")
	appCacheTestWrite(t, filepath.Join(install.GetPath(), "build/module.json"), `[{"name":"test","enable":true}]`)
	next := model.AppDetail{Version: "1.31.9.1", DockerCompose: strings.ReplaceAll(install.DockerCompose, install.Version, "1.31.9.1")}
	for _, dir := range []string{install.GetPath(), filepath.Join(install.App.GetAppResourcePath(), next.Version)} {
		build := filepath.Join(dir, "build")
		appCacheTestWrite(t, filepath.Join(build, "module.catalog.json"), `[{"name":"test","buildMode":"dynamic","params":"--add-module=/tmp/test"}]`)
		for _, file := range []string{"Dockerfile", "Dockerfile.modules", "nginx.conf", "nginx.vh.default.conf", "tmp/pre.sh"} {
			appCacheTestWrite(t, filepath.Join(build, file), "")
		}
	}

	const mirror = "https://apt.lan:8443/custom/ubuntu-ports/"
	buildTask := &task.Task{TaskID: "mirror", Logger: global.LOG}
	if err := executeNginxModuleBuild(install, []string{"test"}, false, mirror, buildTask, false); err != nil {
		t.Fatal(err)
	}
	saved, err := gotenv.Read(install.GetEnvPath())
	if err != nil || saved["CONTAINER_PACKAGE_URL"] != mirror || saved["KEEP"] != "007" {
		t.Fatalf("unexpected saved environment: %v, %v", saved, err)
	}
	if err := os.Remove(argsPath); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAIL_MIRROR_BUILD", "1")
	if err := executeNginxModuleBuild(install, []string{"test"}, true, "http://failed.lan/ubuntu/", buildTask, false); err == nil {
		t.Fatal("expected the forced build to fail")
	}
	t.Setenv("FAIL_MIRROR_BUILD", "0")

	// The failed build must not replace the mirror chosen by the successful build.
	upgrade := appUpgradeContext{original: install, detail: next}
	upgrade.req.DockerCompose = next.DockerCompose
	defer upgrade.cleanup()
	if err := upgrade.prepare(buildTask); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(argsPath)
	if err != nil || !strings.Contains(string(args), "--build-arg\nCONTAINER_PACKAGE_URL="+mirror+"\n") {
		t.Fatalf("upgrade did not pass the saved mirror to Docker: %s, %v", args, err)
	}
}
