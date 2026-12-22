package service

import (
	"os"
	"path/filepath"
	"strconv"

	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/i18n"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
)

var fileBackupSlots = make(chan struct{}, 2)

func (f *FileService) StartFileBackup(source string) (string, error) {
	if !filepath.IsAbs(source) {
		return "", buserr.New("ErrInvalidParams")
	}
	info, err := os.Lstat(source)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", buserr.New("ErrFileBackupNotRegular")
	}

	name := i18n.GetMsgByKey("FileTaskBackup")
	item, err := task.NewTask(name, task.TaskExec, task.TaskScopeTask, "", 1)
	if err != nil {
		return "", err
	}
	item.AddSubTaskWithOps(name, func(t *task.Task) error {
		logFileTaskSources(t, []string{source})
		destination, err := files.BackupFile(t.TaskCtx, source)
		if err != nil {
			return err
		}
		t.Log(i18n.GetMsgWithMap("FileTaskBackupDestination", map[string]interface{}{"path": strconv.Quote(destination)}))
		return nil
	}, nil, 0, 0)
	if err := item.ExecuteQueued(fileBackupSlots, "FileTaskBackupWaiting", func() {}); err != nil {
		return "", err
	}
	return item.TaskID, nil
}
