package apikey_audit

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/1Panel-dev/1Panel/core/app/model"
	"github.com/1Panel-dev/1Panel/core/constant"
	"github.com/1Panel-dev/1Panel/core/global"
	"gorm.io/gorm"
)

const (
	AccessInvalidCredential = "invalid_credential"
	AccessCredentialExpired = "credential_expired"
	AccessUnavailable       = "credential_unavailable"
	AccessTimestampInvalid  = "timestamp_invalid"
	AccessIPNotAllowed      = "ip_not_allowed"
	AccessConfigUnavailable = "configuration_unavailable"
	accessWindow            = time.Minute
	accessMaxBuckets        = 1024
	accessQueueSize         = 64
)

type AccessEvent struct {
	Authenticated bool
	Reason        string
	ClientIP      string
	Identity      string
	KeyID         string
	KeyName       string
	User          string
}

type accessBucket struct {
	success  bool
	identity string
	ip       string
}

type accessJob struct {
	database *gorm.DB
	record   model.OperationLog
	bucket   accessBucket
	at       time.Time
	warn     func()
}

type accessRecorder struct {
	mu         sync.Mutex
	seen       map[accessBucket]time.Time
	limits     [2]accessBudget
	maxBuckets int
	queue      chan accessJob
	start      sync.Once
	write      func(accessJob) error
}

type accessBudget struct {
	tokens float64
	at     time.Time
}

func (b *accessBudget) allow(now time.Time) bool {
	if b.at.IsZero() {
		b.tokens, b.at = 5, now
	} else if elapsed := now.Sub(b.at).Seconds(); elapsed > 0 {
		b.tokens = min(5, b.tokens+elapsed/2)
		b.at = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

var accessAudits = newAccessRecorder(accessQueueSize, accessMaxBuckets, writeAccessAudit)

func newAccessRecorder(queueSize, maxBuckets int, write func(accessJob) error) *accessRecorder {
	return &accessRecorder{
		seen: make(map[accessBucket]time.Time), queue: make(chan accessJob, queueSize),
		maxBuckets: maxBuckets, write: write,
	}
}

func RecordAccess(event AccessEvent) {
	database := global.DB
	if database == nil {
		return
	}
	var warn func()
	if logger := global.LOG; logger != nil {
		warn = func() { logger.Warn("API key access audit could not be stored") }
	}
	accessAudits.enqueue(event, database, time.Now(), warn)
}

func buildAccessAudit(event AccessEvent) (model.OperationLog, accessBucket, bool) {
	record := model.OperationLog{Source: "auth", Node: "local", AuthMethod: "api_key", Status: constant.StatusFailed}
	if ip := net.ParseIP(strings.TrimSpace(event.ClientIP)); ip != nil {
		record.IP = ip.String()
	}
	bucket := accessBucket{success: event.Authenticated, ip: record.IP}
	if event.Authenticated {
		bucket.identity = accessText(event.Identity, 256)
		if bucket.identity == "" {
			return record, bucket, false
		}
		record.Status = constant.StatusSuccess
		record.APIKeyID = accessText(event.KeyID, 160)
		record.APIKeyName = accessText(event.KeyName, 64)
		record.User = accessText(event.User, 128)
		record.DetailZH = "API Key 访问成功"
		record.DetailEN = "API key access succeeded"
		return record, bucket, true
	}
	var label [2]string
	switch event.Reason {
	case AccessInvalidCredential:
		label = [2]string{"凭证无效", "invalid credential"}
	case AccessCredentialExpired:
		label = [2]string{"凭证已到期", "credential expired"}
	case AccessUnavailable:
		label = [2]string{"API 接口或凭证不可用", "API or credential unavailable"}
	case AccessTimestampInvalid:
		label = [2]string{"请求时间戳无效", "invalid request timestamp"}
	case AccessIPNotAllowed:
		label = [2]string{"来源 IP 未获允许", "source IP not allowed"}
	case AccessConfigUnavailable:
		label = [2]string{"鉴权配置不可用", "authentication configuration unavailable"}
	default:
		return record, bucket, false
	}
	bucket.identity = event.Reason
	record.Message = event.Reason
	record.DetailZH = "API Key 鉴权失败：" + label[0]
	record.DetailEN = "API key authentication failed: " + label[1]
	return record, bucket, true
}

func accessText(value string, limit int) string {
	var result []rune
	for _, char := range value {
		if unicode.IsControl(char) || char == unicode.ReplacementChar {
			continue
		}
		result = append(result, char)
		if len(result) == limit {
			break
		}
	}
	return string(result)
}

func (r *accessRecorder) enqueue(event AccessEvent, database *gorm.DB, now time.Time, warn func()) bool {
	record, bucket, ok := buildAccessAudit(event)
	if !ok {
		return false
	}
	record.CreatedAt = now
	r.mu.Lock()
	defer r.mu.Unlock()
	if last, exists := r.seen[bucket]; exists && now.Sub(last) < accessWindow {
		return false
	}
	if len(r.seen) >= r.maxBuckets {
		for key, at := range r.seen {
			if now.Sub(at) >= accessWindow {
				delete(r.seen, key)
			}
		}
		if len(r.seen) >= r.maxBuckets {
			return false
		}
	}
	class := 0
	if event.Authenticated {
		class = 1
	}
	if !r.limits[class].allow(now) {
		return false
	}
	r.start.Do(func() { go r.run() })
	select {
	case r.queue <- accessJob{database: database, record: record, bucket: bucket, at: now, warn: warn}:
		r.seen[bucket] = now
		return true
	default:
		return false
	}
}

func (r *accessRecorder) run() {
	var lastWarning time.Time
	for job := range r.queue {
		if err := r.writeSafely(job); err == nil {
			continue
		}
		r.mu.Lock()
		if current, exists := r.seen[job.bucket]; exists && current.Equal(job.at) {
			delete(r.seen, job.bucket)
		}
		r.mu.Unlock()
		if job.warn != nil && (lastWarning.IsZero() || job.at.Sub(lastWarning) >= time.Minute) {
			lastWarning = job.at
			job.warn()
		}
	}
}

func (r *accessRecorder) writeSafely(job accessJob) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("API key access audit storage failed")
		}
	}()
	return r.write(job)
}

func writeAccessAudit(job accessJob) error {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	return job.database.WithContext(ctx).Create(&job.record).Error
}
