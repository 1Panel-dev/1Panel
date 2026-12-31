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
	"github.com/subosito/gotenv"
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

func checkRuntimeBackupEntry(name string, dir bool) error {
	info, err := os.Lstat(name)
	if err != nil {
		return err
	}
	if (dir && !info.IsDir()) || (!dir && !info.Mode().IsRegular()) {
		return fmt.Errorf("invalid runtime backup entry: %s", name)
	}
	return nil
}

func prepareRuntimeRecover(runtime *model.Runtime, recoverFile, secret string, oldRuntime *model.Runtime) (string, error) {
	extractRoot, err := os.MkdirTemp(path.Dir(recoverFile), ".recover-pkg-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(extractRoot)
	fileOp := files.NewFileOp()
	if err := fileOp.TarGzExtractPro(recoverFile, extractRoot, secret); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(extractRoot)
	if err != nil {
		return "", err
	}
	var root string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := path.Join(extractRoot, entry.Name())
		if err := checkRuntimeBackupEntry(dir, true); err != nil {
			return "", err
		}
		if checkRuntimeBackupEntry(path.Join(dir, "runtime.json"), false) != nil || checkRuntimeBackupEntry(path.Join(dir, "runtime.tar.gz"), false) != nil {
			continue
		}
		if root != "" {
			return "", errors.New("multiple runtime backup directories")
		}
		root = dir
	}
	if root == "" {
		return "", errors.New("invalid runtime backup: expected runtime.json and runtime.tar.gz")
	}
	data, err := os.ReadFile(path.Join(root, "runtime.json"))
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(data, oldRuntime); err != nil {
		return "", fmt.Errorf("unmarshal runtime.json failed: %w", err)
	}
	if oldRuntime.Type != runtime.Type || oldRuntime.Name != runtime.Name ||
		(oldRuntime.Resource == constant.ResourceLocal) != (runtime.Resource == constant.ResourceLocal) {
		return "", errors.New("the current backup file does not match the runtime")
	}
	parent := path.Dir(runtime.GetPath())
	if err := os.MkdirAll(parent, constant.DirPerm); err != nil {
		return "", err
	}
	stageParent, err := os.MkdirTemp(parent, ".recover-"+runtime.Name+"-*")
	if err != nil {
		return "", err
	}
	stageDir := path.Join(stageParent, runtime.Name)
	if err := fileOp.TarGzExtractPro(path.Join(root, "runtime.tar.gz"), stageParent, secret); err != nil {
		_ = os.RemoveAll(stageParent)
		return "", err
	}
	if err := loadRuntimeBackupConfig(stageDir, oldRuntime); err != nil {
		_ = os.RemoveAll(stageParent)
		return "", err
	}
	return stageDir, nil
}

func loadRuntimeBackupConfig(dir string, runtime *model.Runtime) error {
	if err := checkRuntimeBackupEntry(dir, true); err != nil {
		return err
	}
	if runtime.Resource == constant.ResourceLocal {
		return nil
	}
	for name, dest := range map[string]*string{".env": &runtime.Env, "docker-compose.yml": &runtime.DockerCompose} {
		file := path.Join(dir, name)
		if err := checkRuntimeBackupEntry(file, false); err != nil {
			return err
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		*dest = string(data)
	}
	env, err := gotenv.Unmarshal(runtime.Env)
	if err != nil {
		return err
	}
	name := env["CONTAINER_NAME"]
	if strings.TrimSpace(name) == "" || (runtime.ContainerName != "" && runtime.ContainerName != name) {
		return errors.New("missing or inconsistent CONTAINER_NAME in runtime backup")
	}
	runtime.ContainerName = name
	return nil
}

func handleRuntimeRecover(runtime *model.Runtime, recoverFile string, isRollback bool, secret string) (recoverErr error) {
	var oldRuntime model.Runtime
	stageDir, err := prepareRuntimeRecover(runtime, recoverFile, secret, &oldRuntime)
	if err != nil {
		return err
	}
	stageParent := path.Dir(stageDir)
	var skipArchiveRollback, stageInstalled bool
	if !isRollback {
		rollbackFile := path.Join(global.Dir.TmpDir, fmt.Sprintf("runtime/%s_%s.tar.gz", runtime.Name, time.Now().Format(constant.DateTimeSlimLayout)+common.RandStrAndNum(5)))
		if err := os.MkdirAll(path.Dir(rollbackFile), 0700); err != nil {
			_ = os.RemoveAll(stageParent)
			return err
		}
		if err := handleRuntimeBackup(runtime, path.Dir(rollbackFile), path.Base(rollbackFile), "", secret); err != nil {
			_ = os.RemoveAll(stageParent)
			return fmt.Errorf("backup runtime %s for rollback before recover failed: %w", runtime.Name, err)
		}
		defer finishRecover(nil, rollbackFile, &recoverErr, func() error {
			if skipArchiveRollback {
				return nil
			}
			if !stageInstalled {
				return errors.New("refusing to overwrite an unrecognized runtime directory")
			}
			return handleRuntimeRecover(runtime, rollbackFile, true, secret)
		})
	}
	defer os.RemoveAll(stageParent)

	originalRuntime := *runtime
	fileOp := files.NewFileOp()
	runtimeDir := runtime.GetPath()
	backPath := fmt.Sprintf("%s_bak_%s", runtimeDir, common.RandStrAndNum(6))
	renameErr := fileOp.Rename(runtimeDir, backPath)
	if renameErr != nil && !errors.Is(renameErr, os.ErrNotExist) {
		skipArchiveRollback = true
		return renameErr
	}
	originalMoved := renameErr == nil
	var savedDB, startAttempted bool
	restore := func(cause error) error {
		var restoreErr error
		failedPath := runtimeDir + "_failed_" + common.RandStrAndNum(6)
		if stageInstalled {
			restoreErr = fileOp.Rename(runtimeDir, failedPath)
		}
		if originalMoved {
			if restoreErr == nil {
				restoreErr = fileOp.Rename(backPath, runtimeDir)
			}
			if restoreErr != nil {
				restoreErr = fmt.Errorf("original runtime retained at %s: %w", backPath, restoreErr)
			}
		}
		var cleanupErr error
		if stageInstalled && restoreErr == nil {
			cleanupErr = fileOp.DeleteDir(failedPath)
		}
		original := originalRuntime
		if savedDB {
			restoreErr = errors.Join(restoreErr, runtimeRepo.Save(&original))
		}
		if restoreErr == nil && startAttempted && original.Resource != constant.ResourceLocal && original.Status == constant.StatusRunning {
			restoreErr = recreateRuntimeWithResult(&original)
		}
		if restoreErr == nil && cleanupErr == nil {
			skipArchiveRollback = true
			return cause
		}
		return errors.Join(cause, restoreErr, cleanupErr)
	}
	if err := fileOp.Rename(stageDir, runtimeDir); err != nil {
		return restore(err)
	}
	stageInstalled = true
	oldRuntime.ID = runtime.ID
	oldRuntime.CreatedAt = runtime.CreatedAt
	oldRuntime.Message = ""
	if oldRuntime.Resource != constant.ResourceLocal {
		oldRuntime.Status = constant.StatusStarting
	}
	if err := runtimeRepo.Save(&oldRuntime); err != nil {
		return restore(err)
	}
	savedDB = true
	if oldRuntime.Resource != constant.ResourceLocal {
		startAttempted = true
		if err := recreateRuntimeWithResult(&oldRuntime); err != nil {
			return restore(err)
		}
	}
	if originalMoved {
		if err := fileOp.DeleteDir(backPath); err != nil {
			global.LOG.Warnf("remove runtime backup directory %s: %v", backPath, err)
		}
	}
	return nil
}
