package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

const (
	rustFSPartSize        = 32 << 20
	rustFSConcurrency     = 2
	rustFSRequestTimeout  = 30 * time.Second
	rustFSTransferTimeout = 24 * time.Hour
)

type rustFSClient struct {
	*s3.Client
	bucket *string
}

var errRustFSNotFound = errors.New("RustFS: object not found")

// Only expose known error codes. SDK errors can include URLs and server-supplied text.
func rustFSError(err error) error {
	if err == nil {
		return nil
	}
	var missing *types.NotFound
	var cert *tls.CertificateVerificationError
	var api interface{ ErrorCode() string }
	var network net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.As(err, &missing):
		return errRustFSNotFound
	case errors.As(err, &cert):
		return errors.New("RustFS: TLS certificate verification failed")
	case errors.As(err, &api):
		switch code := api.ErrorCode(); code {
		case "NoSuchKey":
			return errRustFSNotFound
		case "AccessDenied", "Forbidden", "InvalidAccessKeyId", "SignatureDoesNotMatch", "NoSuchBucket", "InvalidBucketName", "RequestTimeTooSkewed", "InvalidRegion":
			return errors.New("RustFS: " + code)
		}
	case errors.As(err, &network):
		if network.Timeout() {
			return context.DeadlineExceeded
		}
		return errors.New("RustFS: connection failed")
	}
	return errors.New("RustFS: S3 request failed")
}

func NewRustFSClient(vars map[string]interface{}) (*rustFSClient, error) {
	endpoint, _ := vars["endpoint"].(string)
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || (u.EscapedPath() != "" && u.EscapedPath() != "/") ||
		strings.ContainsAny(endpoint, "?#") || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("RustFS: expected an HTTP or HTTPS S3 API endpoint without a path")
	}
	if port := u.Port(); port != "" {
		if n, e := strconv.ParseUint(port, 10, 16); e != nil || n == 0 {
			return nil, errors.New("RustFS: invalid endpoint port")
		}
	}
	// Bucket discovery has no bucket. For object requests accept plain names only,
	// never an ARN that could change the SDK's target endpoint.
	bucket, _ := vars["bucket"].(string)
	if strings.ContainsAny(bucket, ":/\\?#") || bucket == "." || bucket == ".." {
		return nil, errors.New("RustFS: invalid bucket name")
	}
	access, _ := vars["accessKey"].(string)
	secret, _ := vars["secretKey"].(string)
	if access == "" || secret == "" {
		return nil, errors.New("RustFS: missing access key or secret key")
	}
	region, _ := vars["region"].(string)
	if region == "" {
		region = "us-east-1"
	}
	transport, err := newStorageHTTPTransport(vars)
	if err != nil {
		return nil, err
	}
	httpClient := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	sdk := s3.NewFromConfig(aws.Config{
		Region:           region,
		Credentials:      credentials.NewStaticCredentialsProvider(access, secret, ""),
		HTTPClient:       httpClient,
		RetryMaxAttempts: 2,
	}, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(strings.TrimSuffix(endpoint, "/"))
		o.UsePathStyle = true
	})
	return &rustFSClient{Client: sdk, bucket: aws.String(bucket)}, nil
}

func rustFSKey(key string) *string { return aws.String(strings.TrimLeft(key, "/")) }

// Reject cycles instead of returning an incomplete backup list as a success.
func checkRustFSPage(seen map[string]bool, token *string) error {
	if token == nil || *token == "" || seen[*token] {
		return errors.New("RustFS: invalid pagination token")
	}
	seen[*token] = true
	return nil
}

func (c *rustFSClient) ListBuckets() ([]interface{}, error) {
	ctx, cancel := context.WithTimeout(context.Background(), rustFSRequestTimeout)
	defer cancel()
	pages := s3.NewListBucketsPaginator(c.Client, &s3.ListBucketsInput{})
	result := make([]interface{}, 0)
	seen := make(map[string]bool)
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, rustFSError(err)
		}
		if pages.HasMorePages() {
			if err := checkRustFSPage(seen, page.ContinuationToken); err != nil {
				return nil, err
			}
		}
		for _, b := range page.Buckets {
			result = append(result, aws.ToString(b.Name))
		}
	}
	return result, nil
}

func (c *rustFSClient) ListObjects(prefix string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), rustFSRequestTimeout)
	defer cancel()
	prefix = strings.Trim(prefix, "/")
	if prefix != "" {
		prefix += "/"
	}
	pages := s3.NewListObjectsV2Paginator(c.Client, &s3.ListObjectsV2Input{Bucket: c.bucket, Prefix: aws.String(prefix), Delimiter: aws.String("/")})
	var keys []string
	seen := make(map[string]bool)
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return nil, rustFSError(err)
		}
		if aws.ToBool(page.IsTruncated) {
			if err := checkRustFSPage(seen, page.NextContinuationToken); err != nil {
				return nil, err
			}
		}
		for _, obj := range page.Contents {
			keys = append(keys, aws.ToString(obj.Key))
		}
	}
	return keys, nil
}

func (c *rustFSClient) Size(key string) (int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), rustFSRequestTimeout)
	defer cancel()
	obj, err := c.HeadObject(ctx, &s3.HeadObjectInput{Bucket: c.bucket, Key: rustFSKey(key)})
	if err != nil {
		return 0, rustFSError(err)
	}
	return aws.ToInt64(obj.ContentLength), nil
}

func (c *rustFSClient) Exist(key string) (bool, error) {
	_, err := c.Size(key)
	if errors.Is(err, errRustFSNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (c *rustFSClient) Delete(key string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), rustFSRequestTimeout)
	defer cancel()
	return c.DeleteWithContext(ctx, key)
}

func (c *rustFSClient) DeleteWithContext(ctx context.Context, key string) (bool, error) {
	_, err := c.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: c.bucket, Key: rustFSKey(key)})
	return err == nil, rustFSError(err)
}

// An expired upload deadline must not prevent cleanup of incomplete parts.
func (c *rustFSClient) AbortMultipartUpload(ctx context.Context, in *s3.AbortMultipartUploadInput, opts ...func(*s3.Options)) (*s3.AbortMultipartUploadOutput, error) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), rustFSRequestTimeout)
	defer cancel()
	return c.Client.AbortMultipartUpload(cleanup, in, opts...)
}

func (c *rustFSClient) Upload(ctx context.Context, src, target string) (bool, error) {
	f, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, rustFSTransferTimeout)
		defer cancel()
	}
	tm := transfermanager.New(c, func(o *transfermanager.Options) {
		o.PartSizeBytes = rustFSPartSize
		o.Concurrency = rustFSConcurrency
	})
	_, err = tm.UploadObject(ctx, &transfermanager.UploadObjectInput{Bucket: c.bucket, Key: rustFSKey(target), Body: f})
	return err == nil, rustFSError(err)
}

func (c *rustFSClient) Download(src, target string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), rustFSTransferTimeout)
	defer cancel()
	obj, err := c.GetObject(ctx, &s3.GetObjectInput{Bucket: c.bucket, Key: rustFSKey(src)})
	if err != nil {
		return false, rustFSError(err)
	}
	defer obj.Body.Close()
	dir := filepath.Dir(target)
	if err = os.MkdirAll(dir, 0755); err != nil {
		return false, err
	}
	f, err := os.CreateTemp(dir, ".rustfs-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(f.Name())
	n, copyErr := io.Copy(f, obj.Body)
	closeErr := f.Close()
	if copyErr != nil {
		if errors.Is(copyErr, io.ErrUnexpectedEOF) {
			return false, io.ErrUnexpectedEOF
		}
		return false, rustFSError(copyErr)
	}
	if closeErr != nil {
		return false, closeErr
	}
	if obj.ContentLength != nil && n != *obj.ContentLength {
		return false, io.ErrUnexpectedEOF
	}
	err = os.Rename(f.Name(), target)
	return err == nil, err
}

func (c *rustFSClient) CheckConnection(dir string) (err error) {
	ctx, cancel := context.WithTimeout(context.Background(), rustFSRequestTimeout)
	defer cancel()
	key := rustFSKey(path.Join(dir, ".1panel-check-"+rand.Text()))
	data := []byte("1Panel RustFS")
	_, err = c.PutObject(ctx, &s3.PutObjectInput{Bucket: c.bucket, Key: key, Body: bytes.NewReader(data)})
	if err != nil {
		return rustFSError(err)
	}
	defer func() {
		if _, e := c.Delete(*key); e != nil {
			err = errors.Join(err, fmt.Errorf("RustFS: delete test object: %w", e))
		}
	}()
	obj, err := c.GetObject(ctx, &s3.GetObjectInput{Bucket: c.bucket, Key: key})
	if err != nil {
		return rustFSError(err)
	}
	defer obj.Body.Close()
	got, err := io.ReadAll(io.LimitReader(obj.Body, int64(len(data)+1)))
	if err != nil {
		return rustFSError(err)
	}
	if !bytes.Equal(got, data) {
		return errors.New("RustFS: test object content mismatch")
	}
	_, err = c.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: c.bucket, Prefix: rustFSKey(path.Join(dir, "system_snapshot") + "/"), MaxKeys: aws.Int32(1)})
	return rustFSError(err)
}
