package service

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/minio/minio-go/v7"
)

type downloadRecordRepo struct {
	repo.IBackupRepo
	account model.BackupAccount
}

func (r downloadRecordRepo) Get(...repo.DBOption) (model.BackupAccount, error) { return r.account, nil }

func TestDownloadRecordMinIO(t *testing.T) {
	oldRepo, oldDir := backupRepo, global.Dir.DataDir
	t.Cleanup(func() { backupRepo, global.Dir.DataDir = oldRepo, oldDir })
	for _, status := range []int{http.StatusOK, http.StatusNotFound, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			global.Dir.DataDir = t.TempDir()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet && r.URL.Query().Has("location") {
					fmt.Fprint(w, "<LocationConstraint>us-east-1</LocationConstraint>")
					return
				}
				if r.URL.Path != "/backups/root/dir/file" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				if status != http.StatusOK {
					if r.Method != http.MethodHead {
						t.Errorf("unexpected %s after failed lookup", r.Method)
					}
					w.WriteHeader(status)
					return
				}
				w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
				w.Header().Set("Content-Length", "4")
				if r.Method == http.MethodGet {
					fmt.Fprint(w, "data")
				}
			}))
			defer srv.Close()
			backupRepo = downloadRecordRepo{account: model.BackupAccount{
				Type: constant.MinIo, Bucket: "backups", BackupPath: "root",
				Vars: fmt.Sprintf(`{"endpoint":%q}`, srv.URL),
			}}
			got, err := NewIBackupRecordService().DownloadRecord(dto.DownloadRecord{
				DownloadAccountID: 1, FileDir: "dir", FileName: "file",
			})
			if status == http.StatusOK {
				if err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(got)
				if err != nil || string(data) != "data" {
					t.Fatalf("downloaded %q, %v", data, err)
				}
				return
			}
			if got != "" || err == nil {
				t.Fatalf("DownloadRecord = %q, %v", got, err)
			}
			if status == http.StatusNotFound {
				var missing buserr.BusinessError
				if !errors.As(err, &missing) || missing.Msg != "ErrFileNotFound" || missing.Map["name"] != "root/dir/file" {
					t.Fatalf("unexpected missing file error: %#v", err)
				}
			} else {
				var denied minio.ErrorResponse
				if !errors.As(err, &denied) || denied.StatusCode != status {
					t.Fatalf("lost storage error: %#v", err)
				}
			}
		})
	}
}
