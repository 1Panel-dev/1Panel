package client

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	osssdk "github.com/aliyun/aliyun-oss-go-sdk/oss"
	"golang.org/x/sync/errgroup"
)

type ossClient struct {
	scType    string
	bucketStr string
	client    osssdk.Client
}

func NewOssClient(vars map[string]interface{}) (*ossClient, error) {
	endpoint := strings.TrimSpace(loadParamFromVars("endpoint", vars))
	if !strings.Contains(endpoint, "://") {
		endpoint = "http://" + endpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("invalid OSS endpoint")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	region, _ := vars["region"].(string)
	region = strings.TrimSpace(region)
	if region == "" {
		region = ossRegionFromHost(host)
	}
	if region == "" {
		return nil, fmt.Errorf("cannot determine OSS region from endpoint, please enter the bucket region (e.g. cn-hangzhou)")
	}
	accessKey := loadParamFromVars("accessKey", vars)
	secretKey := loadParamFromVars("secretKey", vars)
	bucketStr := loadParamFromVars("bucket", vars)
	scType, _ := vars["scType"].(string)
	if scType == "" {
		scType = "Standard"
	}
	client, err := osssdk.New(endpoint, accessKey, secretKey,
		osssdk.AuthVersion(osssdk.AuthV4),
		osssdk.Region(region),
		osssdk.UseCname(!strings.HasSuffix(host, ".aliyuncs.com")),
	)
	if err != nil {
		return nil, err
	}

	return &ossClient{scType: scType, bucketStr: bucketStr, client: *client}, nil
}

func ossRegionFromHost(host string) string {
	label, domain, _ := strings.Cut(host, ".")
	switch domain {
	case "aliyuncs.com":
		if !strings.HasPrefix(label, "oss-") || strings.HasPrefix(label, "oss-accelerate") {
			return ""
		}
		return strings.TrimSuffix(strings.TrimPrefix(label, "oss-"), "-internal")
	case "oss.aliyuncs.com":
		return label
	}
	return ""
}

func (o ossClient) ListBuckets() ([]interface{}, error) {
	response, err := o.client.ListBuckets()
	if err != nil {
		return nil, err
	}
	var result []interface{}
	for _, bucket := range response.Buckets {
		result = append(result, bucket.Name)
	}
	return result, err
}

func (o ossClient) Exist(path string) (bool, error) {
	bucket, err := o.client.Bucket(o.bucketStr)
	if err != nil {
		return false, err
	}
	return bucket.IsObjectExist(path)
}

func (o ossClient) Size(path string) (int64, error) {
	bucket, err := o.client.Bucket(o.bucketStr)
	if err != nil {
		return 0, err
	}
	lor, err := bucket.ListObjectsV2(osssdk.Prefix(path))
	if err != nil {
		return 0, err
	}
	if len(lor.Objects) == 0 {
		return 0, fmt.Errorf("no such file %s", path)
	}
	return lor.Objects[0].Size, nil
}

func (o ossClient) Delete(path string) (bool, error) {
	return o.DeleteWithContext(context.Background(), path)
}

func (o ossClient) DeleteWithContext(ctx context.Context, path string) (bool, error) {
	bucket, err := o.client.Bucket(o.bucketStr)
	if err != nil {
		return false, err
	}
	if err := bucket.DeleteObject(path, osssdk.WithContext(ctx)); err != nil {
		return false, err
	}
	return true, nil
}

func (o ossClient) Upload(ctx context.Context, src, target string) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	bucket, err := o.client.Bucket(o.bucketStr)
	if err != nil {
		return false, err
	}
	chunks, err := osssdk.SplitFileByPartSize(src, 200*1024*1024)
	if err != nil {
		return false, err
	}
	storageClass := osssdk.ObjectStorageClass(osssdk.StorageClassType(o.scType))
	if len(chunks) <= 1 {
		err := bucket.PutObjectFromFile(target, src, storageClass, osssdk.WithContext(ctx))
		return err == nil, err
	}

	imur, err := bucket.InitiateMultipartUpload(target, storageClass, osssdk.WithContext(ctx))
	if err != nil {
		return false, err
	}
	parts := make([]osssdk.UploadPart, len(chunks))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(5)
	for i, chunk := range chunks {
		if gctx.Err() != nil {
			break
		}
		g.Go(func() error {
			if err := gctx.Err(); err != nil {
				return err
			}
			part, err := bucket.UploadPartFromFile(imur, src, chunk.Offset, chunk.Size, chunk.Number, osssdk.WithContext(gctx))
			if err != nil {
				return err
			}
			parts[i] = part
			return nil
		})
	}
	if err = g.Wait(); err == nil {
		err = ctx.Err()
	}
	if err == nil {
		_, err = bucket.CompleteMultipartUpload(imur, parts, osssdk.WithContext(ctx))
	}
	if err != nil {
		abortCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		_ = bucket.AbortMultipartUpload(imur, osssdk.WithContext(abortCtx))
		return false, err
	}
	return true, nil
}

func (o ossClient) Download(src, target string) (bool, error) {
	bucket, err := o.client.Bucket(o.bucketStr)
	if err != nil {
		return false, err
	}
	if err := bucket.DownloadFile(src, target, 200*1024*1024, osssdk.Routines(5), osssdk.Checkpoint(true, "")); err != nil {
		return false, err
	}
	return true, nil
}

func (o *ossClient) ListObjects(prefix string) ([]string, error) {
	bucket, err := o.client.Bucket(o.bucketStr)
	if err != nil {
		return nil, err
	}
	lor, err := bucket.ListObjectsV2(osssdk.Prefix(prefix))
	if err != nil {
		return nil, err
	}
	var result []string
	for _, obj := range lor.Objects {
		result = append(result, obj.Key)
	}
	return result, nil
}
