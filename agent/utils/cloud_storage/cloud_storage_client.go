package cloud_storage

import (
	"context"

	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/utils/cloud_storage/client"
)

type CloudStorageClient interface {
	ListBuckets() ([]interface{}, error)
	ListObjects(prefix string) ([]string, error)
	Exist(path string) (bool, error)
	Delete(path string) (bool, error)
	Upload(ctx context.Context, src, target string) (bool, error)
	Download(src, target string) (bool, error)

	Size(path string) (int64, error)
}

type contextDeleter interface {
	DeleteWithContext(ctx context.Context, path string) (bool, error)
}

func DeleteWithContext(ctx context.Context, storage CloudStorageClient, path string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if d, ok := storage.(contextDeleter); ok {
		return d.DeleteWithContext(ctx, path)
	}
	return storage.Delete(path)
}

func NewCloudStorageClient(backupType string, vars map[string]interface{}) (CloudStorageClient, error) {
	switch backupType {
	case constant.Local:
		return client.NewLocalClient(vars)
	case constant.S3:
		return client.NewS3Client(vars)
	case constant.OSS:
		return client.NewOssClient(vars)
	case constant.Sftp:
		return client.NewSftpClient(vars)
	case constant.WebDAV:
		return client.NewWebDAVClient(vars)
	case constant.RustFS:
		return client.NewRustFSClient(vars)
	case constant.MinIo:
		return client.NewMinIoClient(vars)
	case constant.Cos:
		return client.NewCosClient(vars)
	case constant.Kodo:
		return client.NewKodoClient(vars)
	case constant.OneDrive:
		return client.NewOneDriveClient(vars)
	case constant.UPYUN:
		return client.NewUpClient(vars)
	case constant.ALIYUN:
		return client.NewALIClient(vars)
	case constant.GoogleDrive:
		return client.NewGoogleDriveClient(vars)
	default:
		return nil, buserr.WithName("ErrNotSupportType", backupType)
	}
}

func NewCloudStorageClientWithContext(ctx context.Context, backupType string, vars map[string]interface{}) (CloudStorageClient, error) {
	switch backupType {
	case constant.Sftp:
		return client.NewSftpClientWithContext(ctx, vars)
	case constant.WebDAV:
		return client.NewWebDAVClientWithContext(ctx, vars)
	default:
		return NewCloudStorageClient(backupType, vars)
	}
}
