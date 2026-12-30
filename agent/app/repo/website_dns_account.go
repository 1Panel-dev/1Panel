package repo

import (
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"gorm.io/gorm"
)

type WebsiteDnsAccountRepo struct {
}

type IWebsiteDnsAccountRepo interface {
	Page(page, size int, opts ...DBOption) (int64, []model.WebsiteDnsAccount, error)
	GetFirst(opts ...DBOption) (*model.WebsiteDnsAccount, error)
	Create(account model.WebsiteDnsAccount) error
	Update(account model.WebsiteDnsAccount) error
	DeleteBy(opts ...DBOption) error
}

func NewIWebsiteDnsAccountRepo() IWebsiteDnsAccountRepo {
	return &WebsiteDnsAccountRepo{}
}

func (w WebsiteDnsAccountRepo) Page(page, size int, opts ...DBOption) (int64, []model.WebsiteDnsAccount, error) {
	var accounts []model.WebsiteDnsAccount
	db := getDb(opts...).Model(&model.WebsiteDnsAccount{})
	count := int64(0)
	db = db.Count(&count)
	err := db.Limit(size).Offset(size * (page - 1)).Find(&accounts).Error
	return count, accounts, err
}

func (w WebsiteDnsAccountRepo) GetFirst(opts ...DBOption) (*model.WebsiteDnsAccount, error) {
	var account model.WebsiteDnsAccount
	db := getDb(opts...).Model(&model.WebsiteDnsAccount{})
	if err := db.First(&account).Error; err != nil {
		return nil, err
	}
	return &account, nil
}

func (w WebsiteDnsAccountRepo) Create(account model.WebsiteDnsAccount) error {
	return getDb().Create(&account).Error
}

func (w WebsiteDnsAccountRepo) Update(account model.WebsiteDnsAccount) error {
	// Struct updates omit an empty Authorization, preserving the stored credentials.
	db := getDb(WithByID(account.ID), WithByType(account.Type)).Model(&model.WebsiteDnsAccount{})
	if !account.UpdatedAt.IsZero() {
		db = db.Where("updated_at = ?", account.UpdatedAt)
	}
	result := db.Updates(model.WebsiteDnsAccount{Name: account.Name, Authorization: account.Authorization})
	if result.Error == nil && result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}

func (w WebsiteDnsAccountRepo) DeleteBy(opts ...DBOption) error {
	return getDb(opts...).Delete(&model.WebsiteDnsAccount{}).Error
}
