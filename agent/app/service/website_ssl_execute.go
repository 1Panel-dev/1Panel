package service

import (
	"crypto/tls"
	"io"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/i18n"
)

// Serialize issuance, editing, manual execution and deletion per certificate.
var sslOperations sync.Map

// Limit concurrent manual jobs without consuming slots needed by automatic renewal.
var sslExecutionSlots = make(chan struct{}, 4)

func lockSSLOperation(id uint) (func(), error) {
	if _, busy := sslOperations.LoadOrStore(id, struct{}{}); busy {
		return nil, buserr.New("InExecuting")
	}
	return func() { sslOperations.Delete(id) }, nil
}

func (w WebsiteSSLService) Execute(req request.WebsiteSSLExecute) (taskID string, err error) {
	unlock, err := lockSSLOperation(req.ID)
	if err != nil {
		return "", err
	}
	select {
	case sslExecutionSlots <- struct{}{}:
	default:
		unlock()
		return "", buserr.New("TaskIsExecuting")
	}
	release := func() { <-sslExecutionSlots; unlock() }
	defer func() {
		if taskID == "" {
			release()
		}
	}()

	cert, err := websiteSSLRepo.GetFirst(repo.WithByID(req.ID))
	if err != nil {
		return "", err
	}
	if err = validateSSLExecution(cert, req); err != nil {
		return "", err
	}
	name := task.GetTaskName(strconv.FormatUint(uint64(cert.ID), 10), task.TaskExec, "SSL")
	job, err := task.NewTask(name, task.TaskExec, task.TaskScopeWebsite, "", cert.ID)
	if err != nil {
		return "", err
	}
	addSSLExecutionSteps(job, cert, req)
	err = job.ExecuteAsync(func(err error) {
		defer release()
		if err != nil {
			global.LOG.Errorf("execute certificate actions failed, sslID: %d, err: %v", req.ID, err)
		}
	})
	if err != nil {
		return "", err
	}
	return job.TaskID, nil
}

func validateSSLExecution(cert *model.WebsiteSSL, req request.WebsiteSSLExecute) error {
	if req.UpdatedAt.IsZero() || !req.UpdatedAt.Equal(cert.UpdatedAt) {
		return buserr.New("ErrSSLConfigChanged")
	}
	if cert.Status != constant.SSLReady || cert.Provider == constant.Manual || cert.Provider == constant.FromMaster {
		return buserr.New("ErrSSLValid")
	}
	if (!req.PushDir && !req.ExecShell) ||
		(req.PushDir && (!cert.PushDir || len(certificateDirectories(cert.Dir)) == 0)) ||
		(req.ExecShell && (!cert.ExecShell || strings.TrimSpace(cert.Shell) == "")) {
		return buserr.New("ErrInvalidParams")
	}
	pair, err := tls.X509KeyPair([]byte(cert.Pem), []byte(cert.PrivateKey))
	now := time.Now()
	if err != nil || pair.Leaf == nil || now.Before(pair.Leaf.NotBefore) || !now.Before(pair.Leaf.NotAfter) {
		return buserr.New("ErrSSLValid")
	}
	return nil
}

func addSSLExecutionSteps(job *task.Task, cert *model.WebsiteSSL, req request.WebsiteSSLExecute) {
	logger := log.New(io.Discard, "", 0)
	if req.PushDir {
		job.AddSubTaskWithOps(i18n.GetMsgByKey("PushSSLDirectory"), func(*task.Task) error {
			if err := saveCertificateFile(cert, logger); err != nil {
				return buserr.New("ErrSSLDirectoryWrite")
			}
			return nil
		}, nil, 0, 0)
	}
	if req.ExecShell {
		// The command owns its timeout. Keep the lock until it has exited.
		job.AddSubTaskWithOps(i18n.GetMsgByKey("ExecShellStart"), func(*task.Task) error {
			if err := runCertificateShell(cert); err != nil {
				return buserr.New("Failed")
			}
			return nil
		}, nil, 0, 0)
	}
}

// Deployment failures are logged but must not invalidate a successful issuance.
func deployIssuedCertificate(cert *model.WebsiteSSL, logger *log.Logger) {
	_ = saveCertificateFile(cert, logger)
	if !cert.ExecShell {
		return
	}
	printSSLLog(logger, "ExecShellStart", nil)
	if err := runCertificateShell(cert); err != nil {
		printSSLLog(logger, "ErrExecShell", map[string]interface{}{"err": err.Error()})
		return
	}
	printSSLLog(logger, "ExecShellSuccess", nil)
}
