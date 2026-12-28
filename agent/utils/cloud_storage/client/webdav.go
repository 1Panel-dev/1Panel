package client

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"

	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/utils/cloud_storage/client/helper/webdav"
)

type webDAVClient struct {
	Bucket string
	client *webdav.Client
}

func NewWebDAVClient(vars map[string]interface{}) (*webDAVClient, error) {
	return newWebDAVClient(context.Background(), vars)
}

func NewWebDAVClientWithContext(ctx context.Context, vars map[string]interface{}) (*webDAVClient, error) {
	return newWebDAVClient(ctx, vars)
}

func newWebDAVClient(ctx context.Context, vars map[string]interface{}) (*webDAVClient, error) {
	address := loadParamFromVars("address", vars)
	port := loadParamFromVars("port", vars)
	password := loadParamFromVars("password", vars)
	username := loadParamFromVars("username", vars)
	bucket := loadParamFromVars("bucket", vars)

	url := fmt.Sprintf("%s:%s", address, port)
	if len(port) == 0 {
		url = address
	}
	client := webdav.NewClient(url, username, password)
	transport, err := newStorageHTTPTransport(vars)
	if err != nil {
		return nil, err
	}
	client.SetTransport(transport)
	if err := client.ConnectWithContext(ctx); err != nil {
		return nil, err
	}
	return &webDAVClient{Bucket: bucket, client: client}, nil
}

func (s webDAVClient) Upload(ctx context.Context, src, target string) (bool, error) {
	targetFilePath := path.Join(s.Bucket, target)
	srcFile, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer srcFile.Close()

	if err := s.client.WriteStreamWithContext(ctx, targetFilePath, srcFile, constant.DirPerm); err != nil {
		return false, err
	}
	return true, nil
}

func (s webDAVClient) ListBuckets() ([]interface{}, error) {
	var result []interface{}
	return result, nil
}

func (s webDAVClient) Download(src, target string) (bool, error) {
	srcPath := path.Join(s.Bucket, src)
	info, err := s.client.Stat(srcPath)
	if err != nil {
		return false, err
	}
	targetStat, err := os.Stat(target)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	if targetStat != nil && targetStat.Mode().IsRegular() && info.Size() == targetStat.Size() {
		return true, nil
	}
	reader, err := s.client.ReadStream(srcPath)
	if err != nil {
		return false, err
	}
	defer reader.Close()

	tmpFile, err := os.CreateTemp(filepath.Dir(target), ".webdav-*")
	if err != nil {
		return false, err
	}
	tmpPath := tmpFile.Name()
	published := false
	defer func() {
		if !published {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := io.Copy(tmpFile, reader); err != nil {
		return false, err
	}
	if targetStat != nil && targetStat.Mode().IsRegular() {
		if err := tmpFile.Chmod(targetStat.Mode().Perm()); err != nil {
			return false, err
		}
	}
	if err := tmpFile.Close(); err != nil {
		return false, err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return false, err
	}
	published = true
	return true, nil
}

func (s webDAVClient) Exist(pathItem string) (bool, error) {
	if _, err := s.client.Stat(path.Join(s.Bucket, pathItem)); err != nil {
		return false, err
	}
	return true, nil
}

func (s webDAVClient) Size(pathItem string) (int64, error) {
	file, err := s.client.Stat(path.Join(s.Bucket, pathItem))
	if err != nil {
		return 0, err
	}
	return file.Size(), nil
}

func (s webDAVClient) Delete(pathItem string) (bool, error) {
	return s.DeleteWithContext(context.Background(), pathItem)
}

func (s webDAVClient) DeleteWithContext(ctx context.Context, pathItem string) (bool, error) {
	if err := s.client.RemoveAllWithContext(ctx, path.Join(s.Bucket, pathItem)); err != nil {
		return false, err
	}
	return true, nil
}

func (s webDAVClient) ListObjects(prefix string) ([]string, error) {
	files, err := s.client.ReadDir(path.Join(s.Bucket, prefix))
	if err != nil {
		return nil, err
	}
	var result []string
	for _, file := range files {
		result = append(result, file.Name())
	}
	return result, nil
}
