package client

import (
	"context"
	"net"
	"net/http"
	"path"
	"time"

	"github.com/upyun/go-sdk/upyun"
)

type upClient struct {
	bucket string
	client *upyun.UpYun
}

func NewUpClient(vars map[string]interface{}) (*upClient, error) {
	operator := loadParamFromVars("operator", vars)
	password := loadParamFromVars("password", vars)
	bucket := loadParamFromVars("bucket", vars)
	client := upyun.NewUpYun(&upyun.UpYunConfig{
		Bucket:   bucket,
		Operator: operator,
		Password: password,
	})

	return &upClient{bucket: bucket, client: client}, nil
}

func (o upClient) ListBuckets() ([]interface{}, error) {
	var result []interface{}
	return result, nil
}

func (s upClient) Upload(ctx context.Context, src, target string) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	client := *s.client
	config := &upyun.PutObjectConfig{Path: target, LocalPath: src, UseResumeUpload: true}
	if ctx.Done() != nil {
		base := http.DefaultTransport
		if _, ok := ctx.Deadline(); !ok {
			// Match the SDK's direct dialer for callers without a deadline.
			tr := &http.Transport{DialContext: (&net.Dialer{Timeout: time.Minute}).DialContext}
			defer tr.CloseIdleConnections()
			base = tr
		}
		client.SetHTTPClient(&http.Client{Transport: deadlineTransport{ctx: ctx, base: base}})
		// The SDK retries canceled multipart requests forever when this is zero.
		config.MaxResumePutTries = 3
	}
	if _, err := client.GetInfo(path.Dir(src)); err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		_ = client.Mkdir(path.Dir(target))
	}
	if err := client.Put(config); err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, err
	}
	return true, nil
}

func (s upClient) Size(path string) (int64, error) {
	fileInfo, err := s.client.GetInfo(path)
	if err != nil {
		return 0, err
	}
	return fileInfo.Size, nil
}

func (s upClient) DeleteWithContext(ctx context.Context, path string) (bool, error) {
	client := *s.client
	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	client.SetHTTPClient(&http.Client{Transport: deadlineTransport{ctx: ctx, base: tr}})
	s.client = &client
	return s.Delete(path)
}

func (s upClient) Delete(path string) (bool, error) {
	if err := s.client.Delete(&upyun.DeleteObjectConfig{
		Path: path,
	}); err != nil {
		return false, err
	}
	return true, nil
}

func (s upClient) Exist(filePath string) (bool, error) {
	if _, err := s.client.GetInfo(filePath); err != nil {
		return false, err
	}
	return true, nil
}

func (s upClient) Download(src, target string) (bool, error) {
	if _, err := s.client.Get(&upyun.GetObjectConfig{
		Path:      src,
		LocalPath: target,
	}); err != nil {
		return false, err
	}
	return true, nil
}

func (s *upClient) ListObjects(prefix string) ([]string, error) {
	objsChan := make(chan *upyun.FileInfo, 10)
	if err := s.client.List(&upyun.GetObjectsConfig{
		Path:         prefix,
		ObjectsChan:  objsChan,
		MaxListTries: 1,
	}); err != nil {
		return nil, err
	}
	var files []string
	for obj := range objsChan {
		files = append(files, obj.Name)
	}
	return files, nil
}
