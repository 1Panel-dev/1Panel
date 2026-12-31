package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
)

func handleRuntimeBackup(runtime *model.Runtime, backupDir, fileName string, excludes string, secret string) error {
	fileOp := files.NewFileOp()
	tmpDir := fmt.Sprintf("%s/%s", backupDir, strings.ReplaceAll(fileName, ".tar.gz", ""))
	if !fileOp.Stat(tmpDir) {
		if err := os.MkdirAll(tmpDir, os.ModePerm); err != nil {
			return fmt.Errorf("mkdir %s failed, err: %v", backupDir, err)
		}
	}
	defer func() {
		_ = os.RemoveAll(tmpDir)
	}()

	remarkInfo, _ := json.Marshal(runtime)
	remarkInfoPath := fmt.Sprintf("%s/runtime.json", tmpDir)
	if err := fileOp.SaveFile(remarkInfoPath, string(remarkInfo), fs.ModePerm); err != nil {
		return err
	}

	appPath := runtime.GetPath()
	if err := fileOp.TarGzCompressPro(true, appPath, path.Join(tmpDir, "runtime.tar.gz"), secret, excludes); err != nil {
		return err
	}
	if err := fileOp.TarGzCompressPro(true, tmpDir, path.Join(backupDir, fileName), secret, ""); err != nil {
		return err
	}
	return nil
}

func handleRuntimeRecover(runtime *model.Runtime, recoverFile string, isRollback bool, secret string) (recoverErr error) {
	if !isRollback {
		rollbackFile := path.Join(global.Dir.TmpDir, fmt.Sprintf("runtime/%s_%s.tar.gz", runtime.Name, time.Now().Format(constant.DateTimeSlimLayout)+common.RandStrAndNum(5)))
		if err := handleRuntimeBackup(runtime, path.Dir(rollbackFile), path.Base(rollbackFile), "", secret); err != nil {
			return fmt.Errorf("backup runtime %s for rollback before recover failed, err: %v", runtime.Name, err)
		}
		defer finishRecover(nil, rollbackFile, &recoverErr, func() error {
			return handleRuntimeRecover(runtime, rollbackFile, true, secret)
		})
	}
	fileOp := files.NewFileOp()
	if err := fileOp.TarGzExtractPro(recoverFile, path.Dir(recoverFile), secret); err != nil {
		return err
	}
	tmpPath := strings.ReplaceAll(recoverFile, ".tar.gz", "")
	defer os.RemoveAll(tmpPath)

	if !fileOp.Stat(tmpPath+"/runtime.json") || !fileOp.Stat(tmpPath+"/runtime.tar.gz") {
		return errors.New("the wrong recovery package does not have runtime.json or runtime.tar.gz files")
	}
	var oldRuntime model.Runtime
	runtimeJson, err := os.ReadFile(tmpPath + "/runtime.json")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(runtimeJson, &oldRuntime); err != nil {
		return fmt.Errorf("unmarshal runtime.json failed, err: %v", err)
	}
	if oldRuntime.Type != runtime.Type || oldRuntime.Name != runtime.Name {
		return errors.New("the current backup file does not match the application")
	}

	runtimeDir := runtime.GetPath()
	backPath := fmt.Sprintf("%s_bak", runtimeDir)
	renameErr := fileOp.Rename(runtimeDir, backPath)
	if renameErr != nil && !errors.Is(renameErr, os.ErrNotExist) {
		return renameErr
	}
	restore := func(cause error) error {
		if err := fileOp.DeleteDir(runtimeDir); err != nil {
			return errors.Join(cause, err)
		}
		if renameErr == nil {
			return errors.Join(cause, fileOp.Rename(backPath, runtimeDir))
		}
		return cause
	}
	if err := fileOp.CreateDir(runtimeDir, constant.DirPerm); err != nil {
		return restore(err)
	}

	if err := fileOp.TarGzExtractPro(tmpPath+"/runtime.tar.gz", fmt.Sprintf("%s/%s", global.Dir.RuntimeDir, runtime.Type), secret); err != nil {
		global.LOG.Errorf("handle recover from runtime.tar.gz failed, err: %v", err)
		return restore(err)
	}

	if oldRuntime.Resource != constant.ResourceLocal {
		env, err := os.ReadFile(oldRuntime.GetEnvPath())
		if err != nil {
			return restore(err)
		}
		compose, err := os.ReadFile(oldRuntime.GetComposePath())
		if err != nil {
			return restore(err)
		}
		oldRuntime.Env, oldRuntime.DockerCompose = string(env), string(compose)
	}

	oldRuntime.ID = runtime.ID
	oldRuntime.Status = constant.StatusStarting
	if err := runtimeRepo.Save(&oldRuntime); err != nil {
		global.LOG.Errorf("save db app install failed, err: %v", err)
		return restore(err)
	}
	if renameErr == nil {
		_ = fileOp.DeleteDir(backPath)
	}
	go startRuntime(&oldRuntime)
	return nil
}
