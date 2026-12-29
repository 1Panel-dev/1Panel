package task

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/sirupsen/logrus"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/i18n"
	"github.com/google/uuid"
)

type ActionFunc func(*Task) error
type ContextActionFunc func(context.Context, *Task) error
type RollbackFunc func(*Task)

type Task struct {
	TaskCtx context.Context

	Name      string
	TaskID    string
	Logger    *logrus.Logger
	SubTasks  []*SubTask
	Rollbacks []RollbackFunc
	logFile   *os.File
	taskRepo  repo.ITaskRepo
	Task      *model.Task
	ParentID  string
}

type SubTask struct {
	RootTask      *Task
	Name          string
	StepAlias     string
	Retry         int
	Timeout       time.Duration
	Action        ActionFunc
	ContextAction ContextActionFunc
	Rollback      RollbackFunc
	Error         error
	IgnoreErr     bool
}

const (
	TaskInstall   = "TaskInstall"
	TaskUninstall = "TaskUninstall"
	TaskCreate    = "TaskCreate"
	TaskDelete    = "TaskDelete"
	TaskUpgrade   = "TaskUpgrade"
	TaskUpdate    = "TaskUpdate"
	TaskRestart   = "TaskRestart"
	TaskBackup    = "TaskBackup"
	TaskRecover   = "TaskRecover"
	TaskRollback  = "TaskRollback"
	TaskSync      = "TaskSync"
	TaskBuild     = "TaskBuild"
	TaskPull      = "TaskPull"
	TaskImport    = "TaskImport"
	TaskExport    = "TaskExport"
	TaskCommit    = "TaskCommit"
	TaskPush      = "TaskPush"
	TaskClean     = "TaskClean"
	TaskHandle    = "TaskHandle"
	TaskScan      = "TaskScan"
	TaskExec      = "TaskExec"
	TaskBatch     = "TaskBatch"
	TaskProtect   = "TaskProtect"
	TaskConvert   = "TaskConvert"
	TaskSwapSet   = "TaskSwapSet"
)

const (
	TaskScopeWebsite          = "Website"
	TaskScopeAI               = "AI"
	TaskScopeApp              = "App"
	TaskScopeRuntime          = "Runtime"
	TaskScopeDatabase         = "Database"
	TaskScopeCronjob          = "Cronjob"
	TaskScopeClam             = "Clam"
	TaskScopeSystem           = "System"
	TaskScopeFirewall         = "Firewall"
	TaskScopeAppStore         = "AppStore"
	TaskScopeSnapshot         = "Snapshot"
	TaskScopeContainer        = "Container"
	TaskScopeCompose          = "Compose"
	TaskScopeImage            = "Image"
	TaskScopeBackup           = "Backup"
	TaskScopeRuntimeExtension = "RuntimeExtension"
	TaskScopeCustomAppstore   = "CustomAppstore"
	TaskScopeTamper           = "Tamper"
	TaskScopeFileConvert      = "Convert"
	TaskScopeTask             = "Task"
	TaskScopeVm               = "VirtualMachine"
)

func GetTaskName(resourceName, operate, scope string) string {
	return fmt.Sprintf("%s%s [%s]", i18n.GetMsgByKey(operate), i18n.GetMsgByKey(scope), resourceName)
}

func NewTaskWithOps(resourceName, operate, scope, taskID string, resourceID uint) (*Task, error) {
	return NewTask(GetTaskName(resourceName, operate, scope), operate, scope, taskID, resourceID)
}

func CheckTaskIsExecuting(name string) error {
	taskRepo := repo.NewITaskRepo()
	task, _ := taskRepo.GetFirst(taskRepo.WithByStatus(constant.StatusExecuting), repo.WithByName(name))
	if task.ID != "" {
		return buserr.New("TaskIsExecuting")
	}
	return nil
}

func CheckResourceTaskIsExecuting(operate, scope string, resourceID uint) bool {
	taskRepo := repo.NewITaskRepo()
	task, _ := taskRepo.GetFirst(
		taskRepo.WithByStatus(constant.StatusExecuting),
		taskRepo.WithResourceID(resourceID),
		taskRepo.WithOperate(operate),
		repo.WithByType(scope))
	return task.ID != ""
}

func CheckScopeTaskIsExecuting(scope string, resourceID uint) error {
	taskRepo := repo.NewITaskRepo()
	task, _ := taskRepo.GetFirst(
		taskRepo.WithByStatus(constant.StatusExecuting),
		taskRepo.WithResourceID(resourceID),
		repo.WithByType(scope),
	)
	if task.ID != "" {
		return buserr.New("TaskIsExecuting")
	}
	return nil
}

func NewTask(name, operate, taskScope, taskID string, resourceID uint) (*Task, error) {
	if taskID == "" {
		taskID = uuid.New().String()
	}
	logDir := path.Join(global.Dir.TaskDir, taskScope)
	if _, err := os.Stat(logDir); os.IsNotExist(err) {
		if err = os.MkdirAll(logDir, constant.DirPerm); err != nil {
			return nil, fmt.Errorf("failed to create log directory: %w", err)
		}
	}
	logPath := path.Join(global.Dir.TaskDir, taskScope, taskID+".log")
	logger := logrus.New()
	logger.SetFormatter(&SimpleFormatter{})
	logFile, err := os.OpenFile(logPath, os.O_TRUNC|os.O_CREATE|os.O_WRONLY|os.O_APPEND, constant.FilePerm)
	if err != nil {
		return nil, fmt.Errorf("failed to open log file: %w", err)
	}
	logger.SetOutput(logFile)
	taskModel := &model.Task{
		ID:         taskID,
		Name:       name,
		Type:       taskScope,
		LogFile:    logPath,
		Status:     constant.StatusExecuting,
		ResourceID: resourceID,
		Operate:    operate,
	}
	taskRepo := repo.NewITaskRepo()
	ctx, cancel := context.WithCancel(context.Background())
	global.RegisterTaskCancel(taskID, cancel)
	task := &Task{TaskCtx: ctx, TaskID: taskID, Name: name, logFile: logFile, Logger: logger, taskRepo: taskRepo, Task: taskModel}
	return task, nil
}

func ReNewTaskWithOps(resourceName, operate, scope, taskID string, resourceID uint) (*Task, error) {
	return ReNewTask(GetTaskName(resourceName, operate, scope), operate, scope, taskID, resourceID)
}
func ReNewTask(name, operate, taskScope, taskID string, resourceID uint) (*Task, error) {
	taskRepo := repo.NewITaskRepo()
	taskItem, _ := taskRepo.GetFirst(taskRepo.WithByID(taskID))
	if taskItem.ID == "" {
		return NewTask(name, operate, taskScope, taskID, resourceID)
	}
	logDir := path.Join(global.Dir.TaskDir, taskScope)
	if _, err := os.Stat(logDir); err != nil {
		if err = os.MkdirAll(logDir, constant.DirPerm); err != nil {
			return nil, fmt.Errorf("failed to create log directory: %w", err)
		}
	}

	logPath := path.Join(global.Dir.TaskDir, taskScope, taskID+".log")
	logger := logrus.New()
	logger.SetFormatter(&SimpleFormatter{})
	logFile, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, constant.FilePerm)
	if err != nil {
		return nil, fmt.Errorf("failed to open log file: %w", err)
	}
	logger.SetOutput(logFile)
	logger.Print("\n --------------------------------------------------- \n")
	taskItem.Status = constant.StatusExecuting
	task := &Task{TaskID: taskID, Name: name, logFile: logFile, Logger: logger, taskRepo: taskRepo, Task: &taskItem}
	task.updateTask(&taskItem)
	return task, nil
}

func (t *Task) AddSubTask(name string, action ActionFunc, rollback RollbackFunc) {
	subTask := &SubTask{RootTask: t, Name: name, Retry: 0, Timeout: 30 * time.Minute, Action: action, Rollback: rollback}
	t.SubTasks = append(t.SubTasks, subTask)
}

func (t *Task) AddSubTaskWithAlias(key string, action ActionFunc, rollback RollbackFunc) {
	subTask := &SubTask{RootTask: t, Name: i18n.GetMsgByKey(key), StepAlias: key, Retry: 0, Timeout: 30 * time.Minute, Action: action, Rollback: rollback}
	t.SubTasks = append(t.SubTasks, subTask)
}

func (t *Task) AddSubTaskWithOps(name string, action ActionFunc, rollback RollbackFunc, retry int, timeout time.Duration) {
	subTask := &SubTask{RootTask: t, Name: name, Retry: retry, Timeout: timeout, Action: action, Rollback: rollback}
	t.SubTasks = append(t.SubTasks, subTask)
}

func (t *Task) AddSubTaskWithContext(name string, action ContextActionFunc, rollback RollbackFunc, retry int, timeout time.Duration) {
	subTask := &SubTask{RootTask: t, Name: name, Retry: retry, Timeout: timeout, ContextAction: action, Rollback: rollback}
	t.SubTasks = append(t.SubTasks, subTask)
}

func (t *Task) AddSubTaskWithAliasAndOps(key string, action ActionFunc, rollback RollbackFunc, retry int, timeout time.Duration) {
	subTask := &SubTask{RootTask: t, Name: i18n.GetMsgByKey(key), StepAlias: key, Retry: retry, Timeout: timeout, Action: action, Rollback: rollback}
	t.SubTasks = append(t.SubTasks, subTask)
}

func (t *Task) AddSubTaskWithIgnoreErr(name string, action ActionFunc) {
	subTask := &SubTask{RootTask: t, Name: name, Retry: 0, Timeout: 30 * time.Minute, Action: action, Rollback: nil, IgnoreErr: true}
	t.SubTasks = append(t.SubTasks, subTask)
}

func (s *SubTask) Execute() error {
	subTaskName := s.Name
	if s.Name == "" {
		subTaskName = i18n.GetMsgByKey("SubTask")
	}
	if s.ContextAction != nil {
		return s.executeWithContext(subTaskName)
	}
	var err error
	for i := 0; i < s.Retry+1; i++ {
		if i > 0 {
			s.RootTask.Log(i18n.GetWithName("TaskRetry", strconv.Itoa(i)))
		}
		var ctx context.Context
		var cancel context.CancelFunc
		if s.Timeout > 0 {
			ctx, cancel = context.WithTimeout(context.Background(), s.Timeout)
		} else {
			ctx, cancel = context.WithCancel(context.Background())
		}

		// A non-VM action may finish after its receiver has timed out.
		done := make(chan error, 1)
		go func() {
			done <- s.Action(s.RootTask)
		}()

		select {
		case <-ctx.Done():
			cancel()
			s.RootTask.Log(i18n.GetWithName("TaskTimeout", subTaskName))
			err = errors.New("timeout!")
			if s.RootTask.Task.Type == TaskScopeVm {
				<-done
			}
		case err = <-done:
			vmTimedOut := s.RootTask.Task.Type == TaskScopeVm && ctx.Err() != nil
			cancel()
			if vmTimedOut {
				s.RootTask.Log(i18n.GetWithName("TaskTimeout", subTaskName))
				err = errors.New("timeout!")
				break
			}
			if err != nil {
				s.RootTask.Log(i18n.GetWithNameAndErr("SubTaskFailed", subTaskName, err))
				if err.Error() == i18n.GetMsgByKey("ErrShutDown") {
					return err
				}
			} else {
				s.RootTask.Log(i18n.GetWithName("SubTaskSuccess", subTaskName))
				return nil
			}
		}

		if i == s.Retry {
			if s.Rollback != nil {
				s.Rollback(s.RootTask)
			}
		}
		time.Sleep(1 * time.Second)
	}
	return err
}

type nonRetryable struct{ error }

func (e nonRetryable) Unwrap() error { return e.error }

func NonRetryable(err error) error {
	if err == nil || IsNonRetryable(err) {
		return err
	}
	return nonRetryable{err}
}

func IsNonRetryable(err error) bool {
	var target nonRetryable
	return errors.As(err, &target)
}

func (s *SubTask) executeWithContext(subTaskName string) error {
	parentCtx := s.RootTask.TaskCtx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	var err error
	for i := 0; i < s.Retry+1; i++ {
		if parentCtx.Err() != nil {
			return context.Canceled
		}
		if i > 0 {
			s.RootTask.Log(i18n.GetWithName("TaskRetry", strconv.Itoa(i)))
		}
		var ctx context.Context
		var cancel context.CancelFunc
		if s.Timeout > 0 {
			ctx, cancel = context.WithTimeout(parentCtx, s.Timeout)
		} else {
			ctx, cancel = context.WithCancel(parentCtx)
		}

		done := make(chan error, 1)
		go func() {
			done <- s.ContextAction(ctx, s.RootTask)
		}()

		completed := false
		select {
		case <-ctx.Done():
			if s.RootTask.Task.Type == TaskScopeVm {
				<-done
			}
		case err = <-done:
			completed = true
		}
		// A deadline observed after receiving success must not replay a non-VM action.
		attemptErr := ctx.Err()
		cancel()
		if parentCtx.Err() != nil {
			return context.Canceled
		}
		if attemptErr == context.DeadlineExceeded && (!completed || err != nil || s.RootTask.Task.Type == TaskScopeVm) {
			s.RootTask.Log(i18n.GetWithName("TaskTimeout", subTaskName))
			err = errors.New("timeout!")
		} else if err != nil {
			s.RootTask.Log(i18n.GetWithNameAndErr("SubTaskFailed", subTaskName, err))
			if err.Error() == i18n.GetMsgByKey("ErrShutDown") {
				return err
			}
		} else {
			s.RootTask.Log(i18n.GetWithName("SubTaskSuccess", subTaskName))
			return nil
		}

		stopRetry := IsNonRetryable(err)
		if i == s.Retry || stopRetry {
			if s.Rollback != nil {
				s.Rollback(s.RootTask)
			}
			if stopRetry {
				return err
			}
		}
		select {
		case <-parentCtx.Done():
			return context.Canceled
		case <-time.After(time.Second):
		}
	}
	return err
}

func (t *Task) updateTask(task *model.Task) {
	_ = t.taskRepo.Update(context.Background(), task)
}

// ExecuteQueued registers the task before returning and limits concurrent execution.
// Subtasks must use Timeout = 0 and manage their own operation and recovery deadlines
// so that a slot is held until the action and its cleanup have actually returned.
func (t *Task) ExecuteQueued(slots chan struct{}, waitingStep string, onFinish func()) error {
	t.Task.CurrentStep = waitingStep
	if err := t.registerExecution(); err != nil {
		return err
	}
	t.Log(i18n.GetMsgByKey(waitingStep))
	go func() {
		slots <- struct{}{}
		defer func() { <-slots }()
		defer onFinish()
		if err := t.executeRegistered(); err != nil {
			global.LOG.Error(err.Error())
		}
	}()
	return nil
}

func (t *Task) Execute() error {
	if err := t.registerExecution(); err != nil {
		return err
	}
	return t.executeRegistered()
}

// ExecuteAsync publishes the task before acknowledging submission and reports its result after execution.
func (t *Task) ExecuteAsync(onFinish func(error)) error {
	if err := t.registerExecution(); err != nil {
		return err
	}
	go func() { onFinish(t.executeRegistered()) }()
	return nil
}

func (t *Task) registerExecution() error {
	if err := t.taskRepo.Save(context.Background(), t.Task); err != nil {
		t.Close()
		return err
	}
	return nil
}

func (t *Task) executeRegistered() error {
	defer t.Close()
	var err error
	t.Log(i18n.GetWithName("TaskStart", t.Name))
	for i := 0; i < len(t.SubTasks); i++ {
		subTask := t.SubTasks[i]
		t.Task.CurrentStep = subTask.StepAlias
		t.updateTask(t.Task)
		if err = subTask.Execute(); err == nil {
			if subTask.Rollback != nil {
				t.Rollbacks = append(t.Rollbacks, subTask.Rollback)
			}
		} else {
			if subTask.IgnoreErr && (subTask.ContextAction == nil || t.TaskCtx == nil || t.TaskCtx.Err() == nil) {
				err = nil
				continue
			}
			t.Task.ErrorMsg = err.Error()
			if errors.Is(err, context.Canceled) {
				t.Task.Status = constant.StatusCanceled
			} else {
				t.Task.Status = constant.StatusFailed
			}
			for _, rollback := range t.Rollbacks {
				rollback(t)
			}
			t.updateTask(t.Task)
			break
		}
	}
	if t.Task.Status == constant.StatusExecuting {
		t.Task.Status = constant.StatusSuccess
	}
	t.Log("[TASK-END]")
	t.Task.EndAt = time.Now()
	t.updateTask(t.Task)
	return err
}

func (t *Task) Close() {
	_ = t.logFile.Close()
	global.RemoveTaskCancel(t.TaskID)
}

func (t *Task) DeleteLogFile() {
	_ = os.Remove(t.Task.LogFile)
}

func (t *Task) LogWithStatus(msg string, err error) {
	if err != nil {
		t.Logger.Print(i18n.GetWithNameAndErr("FailedStatus", msg, err))
	} else {
		t.Logger.Print(i18n.GetWithName("SuccessStatus", msg))
	}
}

func (t *Task) Log(msg string) {
	t.Logger.Print(msg)
}

func (t *Task) Logf(format string, v ...any) {
	t.Logger.Printf(format, v...)
}

func (t *Task) LogFailed(msg string) {
	t.Logger.Println(msg + i18n.GetMsgByKey("Failed"))
}

func (t *Task) LogFailedWithErr(msg string, err error) {
	t.Logger.Printf("%s %s : %s", msg, i18n.GetMsgByKey("Failed"), err.Error())
}

func (t *Task) LogSuccess(msg string) {
	t.Logger.Println(msg + " " + i18n.GetMsgByKey("Success"))
}
func (t *Task) LogSuccessF(format string, v ...any) {
	t.Logger.Println(fmt.Sprintf(format, v...) + i18n.GetMsgByKey("Success"))
}

func (t *Task) LogStart(msg string) {
	t.Logger.Printf("%s%s", i18n.GetMsgByKey("Start"), msg)
}

func (t *Task) LogWithOps(operate, msg string) {
	t.Logger.Printf("%s%s", i18n.GetMsgByKey(operate), msg)
}

func (t *Task) LogSuccessWithOps(operate, msg string) {
	t.Logger.Printf("%s%s%s", i18n.GetMsgByKey(operate), msg, i18n.GetMsgByKey("Success"))
}

func (t *Task) LogFailedWithOps(operate, msg string, err error) {
	t.Logger.Printf("%s%s : %s ", msg, i18n.GetMsgByKey("Failed"), err.Error())
}

func (t *Task) LogWithProgress(msg string, current int, total int) {
	const barWidth = 10
	filled := int(float64(current) / float64(total) * 100 / 10)
	if filled > barWidth {
		filled = barWidth
	}
	if filled < 0 {
		filled = 0
	}
	bar := strings.Repeat("=", filled) + strings.Repeat("-", barWidth-filled)
	t.Logger.Printf("%s [%s] %.2f%%", msg, bar, float64(current)/float64(total)*100)
}

type SimpleFormatter struct{}

func (f *SimpleFormatter) Format(entry *logrus.Entry) ([]byte, error) {
	timestamp := entry.Time.Format("2006/01/02 15:04:05")
	message := fmt.Sprintf("%s %s\n", timestamp, entry.Message)
	return []byte(message), nil
}
