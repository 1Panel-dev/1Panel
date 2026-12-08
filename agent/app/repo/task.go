package repo

import (
	"context"
	"time"

	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"gorm.io/gorm"
)

type TaskRepo struct {
}

type ITaskRepo interface {
	Save(ctx context.Context, task *model.Task) error
	GetFirst(opts ...DBOption) (model.Task, error)
	GetExecutingTask(scope string, resourceID uint) (model.Task, error)
	Page(page, size int, opts ...DBOption) (int64, []model.Task, error)
	Update(ctx context.Context, task *model.Task) error
	UpdateRunningTaskToFailed(opts ...DBOption) error
	CountExecutingTask(opts ...DBOption) (int64, error)
	Delete(opts ...DBOption) error
	DeleteAll() error

	WithByID(id string) DBOption
	WithByIDNotIn(ids []string) DBOption
	WithResourceID(id uint) DBOption
	WithOperate(taskOperate string) DBOption
	WithByStatus(status string) DBOption
	WithoutScopes(scopes ...string) DBOption
	WithoutScopeOperation(scope, operation string) DBOption
}

func NewITaskRepo() ITaskRepo {
	return &TaskRepo{}
}

func getTaskDb(opts ...DBOption) *gorm.DB {
	db := global.TaskDB
	for _, opt := range opts {
		db = opt(db)
	}
	return db
}

func getTaskTx(ctx context.Context, opts ...DBOption) *gorm.DB {
	tx, ok := ctx.Value(constant.DB).(*gorm.DB)
	if ok {
		for _, opt := range opts {
			tx = opt(tx)
		}
		return tx
	}
	return getTaskDb(opts...)
}

func (t TaskRepo) WithByID(id string) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		return g.Where("id = ?", id)
	}
}

func (t TaskRepo) WithByIDNotIn(ids []string) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		return g.Where("id not in (?)", ids)
	}
}

func (t TaskRepo) WithOperate(taskOperate string) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		return g.Where("operate = ?", taskOperate)
	}
}

func (t TaskRepo) WithResourceID(id uint) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		return g.Where("resource_id = ?", id)
	}
}

func (t TaskRepo) WithByStatus(status string) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		return g.Where("status = ?", status)
	}
}

func (t TaskRepo) Save(ctx context.Context, task *model.Task) error {
	return getTaskTx(ctx).Save(&task).Error
}

func (t TaskRepo) GetFirst(opts ...DBOption) (model.Task, error) {
	var task model.Task
	db := getTaskDb(opts...).Model(&model.Task{})
	if err := db.First(&task).Error; err != nil {
		return task, err
	}
	return task, nil
}

func (t TaskRepo) GetExecutingTask(scope string, resourceID uint) (model.Task, error) {
	var item model.Task
	err := getTaskDb(WithByType(scope), t.WithResourceID(resourceID), t.WithByStatus(constant.StatusExecuting)).Order("created_at DESC").Limit(1).Find(&item).Error
	return item, err
}

func (t TaskRepo) Page(page, size int, opts ...DBOption) (int64, []model.Task, error) {
	var tasks []model.Task
	db := getTaskDb(opts...).Model(&model.Task{})
	count := int64(0)
	db = db.Count(&count)
	err := db.Limit(size).Offset(size * (page - 1)).Find(&tasks).Error
	return count, tasks, err
}

func (t TaskRepo) Update(ctx context.Context, task *model.Task) error {
	return getTaskTx(ctx).Save(&task).Error
}

func (t TaskRepo) UpdateRunningTaskToFailed(opts ...DBOption) error {
	opts = append(opts, t.WithByStatus(constant.StatusExecuting))
	return getTaskDb(opts...).Model(&model.Task{}).Updates(map[string]interface{}{
		"status": constant.StatusFailed, "error_msg": constant.InterruptedMsg, "end_at": time.Now(),
	}).Error
}

func (t TaskRepo) CountExecutingTask(opts ...DBOption) (int64, error) {
	var count int64
	opts = append(opts, t.WithByStatus(constant.StatusExecuting))
	err := getTaskDb(opts...).Model(&model.Task{}).Count(&count).Error
	return count, err
}

func (t TaskRepo) WithoutScopes(scopes ...string) DBOption {
	excluded := append([]string(nil), scopes...)
	return func(db *gorm.DB) *gorm.DB {
		if len(excluded) == 0 {
			return db
		}
		return db.Where("type IS NULL OR type NOT IN ?", excluded)
	}
}

func (t TaskRepo) WithoutScopeOperation(scope, operation string) DBOption {
	return func(db *gorm.DB) *gorm.DB {
		return db.Where("(COALESCE(type, '') <> ? OR COALESCE(operate, '') <> ?)", scope, operation)
	}
}

func (t TaskRepo) Delete(opts ...DBOption) error {
	db := global.TaskDB
	for _, opt := range opts {
		db = opt(db)
	}
	return db.Delete(&model.Task{}).Error
}

func (t TaskRepo) DeleteAll() error {
	return global.TaskDB.Where("1 = 1").Delete(&model.Task{}).Error
}
