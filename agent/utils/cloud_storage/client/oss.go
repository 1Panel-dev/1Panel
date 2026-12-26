package client

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	osssdk "github.com/aliyun/aliyun-oss-go-sdk/oss"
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
	bucket, err := o.client.Bucket(o.bucketStr)
	if err != nil {
		return false, err
	}
	if err := bucket.DeleteObject(path); err != nil {
		return false, err
	}
	return true, nil
}

// The SDK's multipart workers drop WithContext, and its timeout connection is private.
type ossUploadConn struct {
	net.Conn
	timeouts osssdk.HTTPTimeout
}

func (c ossUploadConn) Read(p []byte) (int, error) {
	if timeout := c.timeouts.ReadWriteTimeout; timeout > 0 {
		_ = c.SetReadDeadline(time.Now().Add(timeout))
	}
	n, err := c.Conn.Read(p)
	c.setLongReadDeadline()
	return n, err
}

func (c ossUploadConn) Write(p []byte) (int, error) {
	if timeout := c.timeouts.ReadWriteTimeout; timeout > 0 {
		_ = c.SetWriteDeadline(time.Now().Add(timeout))
	}
	n, err := c.Conn.Write(p)
	c.setLongReadDeadline()
	return n, err
}

func (c ossUploadConn) setLongReadDeadline() {
	if timeout := c.timeouts.LongTimeout; timeout > 0 {
		_ = c.SetReadDeadline(time.Now().Add(timeout))
	}
}

func ossUploadTransport(cfg *osssdk.Config) *http.Transport {
	timeouts := cfg.HTTPTimeout
	dialer := net.Dialer{Timeout: timeouts.ConnectTimeout, KeepAlive: 30 * time.Second}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			c := ossUploadConn{conn, timeouts}
			c.setLongReadDeadline()
			return c, nil
		},
		MaxIdleConns:          cfg.HTTPMaxConns.MaxIdleConns,
		MaxIdleConnsPerHost:   cfg.HTTPMaxConns.MaxIdleConnsPerHost,
		MaxConnsPerHost:       cfg.HTTPMaxConns.MaxConnsPerHost,
		IdleConnTimeout:       timeouts.IdleConnTimeout,
		ResponseHeaderTimeout: timeouts.HeaderTimeout,
	}
}

func (o ossClient) Upload(ctx context.Context, src, target string) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	client := &o.client
	if ctx.Done() != nil {
		cfg := client.Config
		tr := ossUploadTransport(cfg)
		defer tr.CloseIdleConnections()
		var err error
		client, err = osssdk.New(cfg.Endpoint, cfg.AccessKeyID, cfg.AccessKeySecret,
			osssdk.AuthVersion(cfg.AuthVersion), osssdk.Region(cfg.Region), osssdk.UseCname(cfg.IsCname),
			osssdk.HTTPClient(&http.Client{Transport: deadlineTransport{ctx: ctx, base: tr}}))
		if err != nil {
			return false, err
		}
	}
	bucket, err := client.Bucket(o.bucketStr)
	if err != nil {
		return false, err
	}
	if err := bucket.UploadFile(target, src,
		200*1024*1024,
		osssdk.Routines(5),
		osssdk.Checkpoint(true, ""),
		osssdk.ObjectStorageClass(osssdk.StorageClassType(o.scType))); err != nil {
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
