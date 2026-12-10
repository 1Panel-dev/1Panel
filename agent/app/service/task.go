package service

import (
	"os"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/dto/response"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	"github.com/1Panel-dev/1Panel/agent/utils/taskscope"
)

type TaskLogService struct {
	grantedScopes []string
}

type ITaskLogService interface {
	Page(req dto.SearchTaskLogReq) (int64, []dto.TaskDTO, error)
	ReadByLine(req request.TaskLogReadReq) (*response.FileLineContent, error)
	SyncForRestart() error
	CountExecutingTask() (int64, error)
}

func NewITaskService(grantedScopes ...string) ITaskLogService {
	return &TaskLogService{grantedScopes: append([]string(nil), grantedScopes...)}
}

func (u *TaskLogService) Page(req dto.SearchTaskLogReq) (int64, []dto.TaskDTO, error) {
	excluded, err := taskscope.ReadExclusions(u.grantedScopes...)
	if err != nil {
		return 0, nil, err
	}
	opts := []repo.DBOption{
		repo.WithOrderDesc("created_at"),
		taskRepo.WithoutScopes(excluded...),
	}
	if req.TaskID != "" {
		opts = append(opts, taskRepo.WithByID(req.TaskID))
	}
	if req.ResourceID != 0 {
		opts = append(opts, taskRepo.WithResourceID(req.ResourceID))
	}
	if req.Operate != "" {
		opts = append(opts, taskRepo.WithOperate(req.Operate))
	}
	if req.Status != "" {
		opts = append(opts, repo.WithByStatus(req.Status))
	}
	if req.Type != "" {
		opts = append(opts, repo.WithByType(req.Type))
	}

	total, tasks, err := taskRepo.Page(
		req.Page,
		req.PageSize,
		opts...,
	)
	var items []dto.TaskDTO
	for _, t := range tasks {
		item := dto.TaskDTO{
			Task: t,
		}
		items = append(items, item)
	}
	return total, items, err
}

func (u *TaskLogService) ReadByLine(req request.TaskLogReadReq) (*response.FileLineContent, error) {
	excluded, err := taskscope.ReadExclusions(u.grantedScopes...)
	if err != nil {
		return nil, err
	}
	opts := []repo.DBOption{taskRepo.WithoutScopes(excluded...)}
	if req.TaskID != "" {
		opts = append(opts, taskRepo.WithByID(req.TaskID))
	} else {
		opts = append(opts, repo.WithOrderRuleBy("created_at", "desc"), repo.WithByType(req.TaskType), taskRepo.WithResourceID(req.ResourceID))
		if req.TaskOperate != "" {
			opts = append(opts, taskRepo.WithOperate(req.TaskOperate))
		}
	}
	taskModel, err := taskRepo.GetFirst(opts...)
	if err != nil {
		return nil, err
	}

	file, err := os.Open(taskModel.LogFile)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}

	var (
		lines       []string
		isEndOfFile bool
		scope       string
		logFileRes  *dto.LogFileRes
	)
	if stat.Size() > files.MaxReadFileSize {
		lines, _ = files.TailFromEnd(taskModel.LogFile, req.PageSize)
		isEndOfFile = true
		scope = "tail"
	} else {
		logFileRes, err = files.ReadFileByLine(taskModel.LogFile, req.Page, req.PageSize, req.Latest)
		if err != nil {
			return nil, err
		}
		scope = "page"
		lines = logFileRes.Lines
	}

	res := &response.FileLineContent{
		End:        isEndOfFile,
		Path:       taskModel.LogFile,
		TaskStatus: taskModel.Status,
		Lines:      lines,
		Scope:      scope,
	}
	if logFileRes != nil {
		res.TotalLines = logFileRes.TotalLines
		res.Total = logFileRes.TotalPages
		res.End = logFileRes.IsEndOfFile
	}
	return res, nil
}

func (u *TaskLogService) SyncForRestart() error {
	excluded, err := taskscope.RecoveryExclusions()
	if err != nil {
		return err
	}
	// Core resumes cluster uninstall tasks from the shared task database.
	return taskRepo.UpdateRunningTaskToFailed(
		taskRepo.WithoutScopes(excluded...),
		taskRepo.WithoutScopeOperation("Cluster", "TaskClusterUninstall"),
	)
}

func (u *TaskLogService) CountExecutingTask() (int64, error) {
	excluded, err := taskscope.ReadExclusions(u.grantedScopes...)
	if err != nil {
		return 0, err
	}
	return taskRepo.CountExecutingTask(taskRepo.WithoutScopes(excluded...))
}
