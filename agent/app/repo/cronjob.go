package repo

import (
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type CronjobRepo struct{}

type ICronjobRepo interface {
	Get(opts ...DBOption) (model.Cronjob, error)
	GetRecord(opts ...DBOption) (model.JobRecords, error)
	RecordFirst(id uint) (model.JobRecords, error)
	ListRecord(opts ...DBOption) ([]model.JobRecords, error)
	List(opts ...DBOption) ([]model.Cronjob, error)
	Page(limit, offset int, opts ...DBOption) (int64, []model.Cronjob, error)
	Create(cronjob *model.Cronjob) error
	WithByJobID(id int) DBOption
	WithByDbName(name string) DBOption
	WithByDownloadAccountID(id uint) DBOption
	WithByRecordDropID(id int) DBOption
	WithByRecordFile(file string) DBOption
	Save(id uint, cronjob model.Cronjob) error
	Update(id uint, vars map[string]interface{}) error
	Delete(opts ...DBOption) error
	DeleteRecord(opts ...DBOption) error
	AddUnexecutedRecord(cronjobID uint, message string) error
	StartRecords(cronjobID uint, scheduled bool) (model.JobRecords, error)
	InterruptRecord(record model.JobRecords) (bool, error)
	EndRecords(record model.JobRecords, status, message string)
	PageRecords(page, size int, opts ...DBOption) (int64, []model.JobRecords, error)
}

func NewICronjobRepo() ICronjobRepo {
	return &CronjobRepo{}
}

func (u *CronjobRepo) Get(opts ...DBOption) (model.Cronjob, error) {
	var cronjob model.Cronjob
	db := global.DB
	for _, opt := range opts {
		db = opt(db)
	}
	err := db.First(&cronjob).Error
	return cronjob, err
}

func (u *CronjobRepo) GetRecord(opts ...DBOption) (model.JobRecords, error) {
	var record model.JobRecords
	db := global.DB
	for _, opt := range opts {
		db = opt(db)
	}
	err := db.First(&record).Error
	return record, err
}

func (u *CronjobRepo) List(opts ...DBOption) ([]model.Cronjob, error) {
	var cronjobs []model.Cronjob
	db := global.DB.Model(&model.Cronjob{})
	for _, opt := range opts {
		db = opt(db)
	}
	err := db.Find(&cronjobs).Error
	return cronjobs, err
}

func (u *CronjobRepo) ListRecord(opts ...DBOption) ([]model.JobRecords, error) {
	var cronjobs []model.JobRecords
	db := global.DB.Model(&model.JobRecords{})
	for _, opt := range opts {
		db = opt(db)
	}
	err := db.Find(&cronjobs).Error
	return cronjobs, err
}

func (u *CronjobRepo) Page(page, size int, opts ...DBOption) (int64, []model.Cronjob, error) {
	var cronjobs []model.Cronjob
	db := global.DB.Model(&model.Cronjob{})
	for _, opt := range opts {
		db = opt(db)
	}
	count := int64(0)
	db = db.Count(&count)
	err := db.Limit(size).Offset(size * (page - 1)).Find(&cronjobs).Error
	return count, cronjobs, err
}

func (u *CronjobRepo) RecordFirst(id uint) (model.JobRecords, error) {
	var record model.JobRecords
	err := global.DB.Where("cronjob_id = ?", id).Order("created_at desc").First(&record).Error
	return record, err
}

func (u *CronjobRepo) PageRecords(page, size int, opts ...DBOption) (int64, []model.JobRecords, error) {
	var cronjobs []model.JobRecords
	db := global.DB.Model(&model.JobRecords{})
	for _, opt := range opts {
		db = opt(db)
	}
	count := int64(0)
	db = db.Count(&count)
	err := db.Order("created_at desc").Limit(size).Offset(size * (page - 1)).Find(&cronjobs).Error
	return count, cronjobs, err
}

func (u *CronjobRepo) Create(cronjob *model.Cronjob) error {
	return global.DB.Create(cronjob).Error
}

func (c *CronjobRepo) WithByJobID(id int) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		return g.Where("cronjob_id = ?", id)
	}
}

func (c *CronjobRepo) WithByDbName(name string) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		return g.Where("db_name = ?", name)
	}
}

func (c *CronjobRepo) WithByDownloadAccountID(id uint) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		return g.Where("download_account_id = ?", id)
	}
}

func (c *CronjobRepo) WithByRecordFile(file string) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		return g.Where("records = ?", file)
	}
}

func (c *CronjobRepo) WithByRecordDropID(id int) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		return g.Where("id < ?", id)
	}
}

func (u *CronjobRepo) AddUnexecutedRecord(cronjobID uint, message string) error {
	return global.DB.Create(&model.JobRecords{
		CronjobID: cronjobID,
		StartTime: time.Now(),
		Status:    constant.StatusUnexecuted,
		Message:   message,
	}).Error
}

type activeCronjobRun struct {
	ready    chan struct{}
	recordID uint
	err      error
}

var activeCronjobRuns sync.Map

func (u *CronjobRepo) StartRecords(cronjobID uint, scheduled bool) (model.JobRecords, error) {
	run := &activeCronjobRun{ready: make(chan struct{})}
	existing, loaded := activeCronjobRuns.LoadOrStore(cronjobID, run)
	if loaded {
		if !scheduled {
			return model.JobRecords{}, nil
		}
		active := existing.(*activeCronjobRun)
		<-active.ready
		if active.err != nil {
			return model.JobRecords{}, active.err
		}
		return model.JobRecords{}, u.incrementSkippedCount(active.recordID)
	}
	record := model.JobRecords{CronjobID: cronjobID, StartTime: time.Now(), TaskID: uuid.New().String(), Status: constant.StatusWaiting}
	run.err = global.DB.Create(&record).Error
	run.recordID = record.ID
	close(run.ready)
	if run.err != nil {
		activeCronjobRuns.Delete(cronjobID)
	}
	return record, run.err
}

func (u *CronjobRepo) InterruptRecord(record model.JobRecords) (bool, error) {
	if current, ok := activeCronjobRuns.Load(record.CronjobID); ok {
		run := current.(*activeCronjobRun)
		<-run.ready
		if run.recordID == record.ID {
			return false, nil
		}
	}
	return u.updateRecord(record.ID, map[string]interface{}{
		"status":  constant.StatusFailed,
		"message": constant.InterruptedMsg,
	}, WithByStatus(constant.StatusWaiting))
}

func (u *CronjobRepo) EndRecords(record model.JobRecords, status, message string) {
	errMap := make(map[string]interface{})
	errMap["records"] = record.Records
	errMap["status"] = status
	errMap["file"] = record.File
	errMap["message"] = message
	errMap["task_id"] = record.TaskID
	errMap["interval"] = time.Since(record.StartTime).Milliseconds()
	_, err := u.updateRecord(record.ID, errMap)
	activeCronjobRuns.Delete(record.CronjobID)
	if err != nil {
		global.LOG.Errorf("finish cronjob record %d failed: %v", record.ID, err)
	}
}

func (u *CronjobRepo) updateRecord(id uint, values map[string]interface{}, opts ...DBOption) (bool, error) {
	result := getDb(opts...).Model(&model.JobRecords{}).Where("id = ?", id).Updates(values)
	return result.RowsAffected > 0, result.Error
}

func (u *CronjobRepo) incrementSkippedCount(id uint) error {
	return getDb(WithByID(id)).Model(&model.JobRecords{}).UpdateColumn("skipped_count", gorm.Expr("skipped_count + 1")).Error
}

func (u *CronjobRepo) Save(id uint, cronjob model.Cronjob) error {
	return global.DB.Model(&model.Cronjob{}).Where("id = ?", id).Save(&cronjob).Error
}
func (u *CronjobRepo) Update(id uint, vars map[string]interface{}) error {
	return global.DB.Model(&model.Cronjob{}).Where("id = ?", id).Updates(vars).Error
}

func (u *CronjobRepo) Delete(opts ...DBOption) error {
	db := global.DB
	for _, opt := range opts {
		db = opt(db)
	}
	return db.Delete(&model.Cronjob{}).Error
}
func (u *CronjobRepo) DeleteRecord(opts ...DBOption) error {
	db := global.DB
	for _, opt := range opts {
		db = opt(db)
	}
	return db.Delete(&model.JobRecords{}).Error
}
