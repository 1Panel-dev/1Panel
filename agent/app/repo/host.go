package repo

import (
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/encrypt"
	"gorm.io/gorm"
)

type HostRepo struct{}

type IHostRepo interface {
	ListUsers() ([]string, error)
	WithHostOrder(field, order string) DBOption
	Get(opts ...DBOption) (model.Host, error)
	GetList(opts ...DBOption) ([]model.Host, error)
	Page(limit, offset int, opts ...DBOption) (int64, []model.Host, error)
	Create(host *model.Host) error
	Update(id uint, vars map[string]interface{}) error
	BatchUpdateGroup(ids []uint, groupID uint) error
	UpdateGroup(group, newGroup uint) error
	Delete(opts ...DBOption) error

	WithByInfo(info string) DBOption
	WithByPort(port uint) DBOption
	WithByUser(user string) DBOption

	SyncCert(data []model.RootCert) error
	GetCert(opts ...DBOption) (model.RootCert, error)
	PageCert(limit, offset int, opts ...DBOption) (int64, []model.RootCert, error)
	ListCert(opts ...DBOption) ([]model.RootCert, error)
	SaveCert(cert *model.RootCert) error
	UpdateCert(id uint, vars map[string]interface{}) error
	DeleteCert(opts ...DBOption) error
}

func NewIHostRepo() IHostRepo {
	return &HostRepo{}
}

func (h *HostRepo) Get(opts ...DBOption) (model.Host, error) {
	var host model.Host
	db := global.DB
	for _, opt := range opts {
		db = opt(db)
	}
	err := db.First(&host).Error
	return host, err
}

func (h *HostRepo) GetList(opts ...DBOption) ([]model.Host, error) {
	var hosts []model.Host
	db := global.DB.Model(&model.Host{})
	for _, opt := range opts {
		db = opt(db)
	}
	err := db.Find(&hosts).Error
	return hosts, err
}

func (h *HostRepo) Page(page, size int, opts ...DBOption) (int64, []model.Host, error) {
	var hosts []model.Host
	db := global.DB.Model(&model.Host{})
	for _, opt := range opts {
		db = opt(db)
	}
	count := int64(0)
	db = db.Count(&count)
	err := db.Limit(size).Offset(size * (page - 1)).Find(&hosts).Error
	return count, hosts, err
}

func (h *HostRepo) WithByInfo(info string) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		if len(info) == 0 {
			return g
		}
		infoStr := "%" + info + "%"
		return g.Where("(name LIKE ? OR addr LIKE ? OR description LIKE ?)", infoStr, infoStr, infoStr)
	}
}

func (h *HostRepo) WithByPort(port uint) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		return g.Where("port = ?", port)
	}
}

func (h *HostRepo) WithByUser(user string) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		return g.Where("user = ?", user)
	}
}

func (h *HostRepo) Create(host *model.Host) error {
	return global.DB.Create(host).Error
}

func (h *HostRepo) Update(id uint, vars map[string]interface{}) error {
	return global.DB.Model(&model.Host{}).Where("id = ?", id).Updates(vars).Error
}

func (h *HostRepo) BatchUpdateGroup(ids []uint, groupID uint) error {
	return global.DB.Model(&model.Host{}).Where("id IN ?", ids).Update("group_id", groupID).Error
}

func (h *HostRepo) UpdateGroup(group, newGroup uint) error {
	return global.DB.Model(&model.Host{}).Where("group_id = ?", group).Updates(map[string]interface{}{"group_id": newGroup}).Error
}

func (h *HostRepo) Delete(opts ...DBOption) error {
	db := global.DB
	for _, opt := range opts {
		db = opt(db)
	}
	return db.Delete(&model.Host{}).Error
}

func (u *HostRepo) GetCert(opts ...DBOption) (model.RootCert, error) {
	var cert model.RootCert
	db := global.DB
	for _, opt := range opts {
		db = opt(db)
	}
	err := db.First(&cert).Error
	return cert, err
}

func (u *HostRepo) PageCert(page, size int, opts ...DBOption) (int64, []model.RootCert, error) {
	var ops []model.RootCert
	db := global.DB.Model(&model.RootCert{})
	for _, opt := range opts {
		db = opt(db)
	}
	count := int64(0)
	db = db.Count(&count)
	err := db.Limit(size).Offset(size * (page - 1)).Find(&ops).Error
	return count, ops, err
}

func (u *HostRepo) ListCert(opts ...DBOption) ([]model.RootCert, error) {
	var ops []model.RootCert
	db := global.DB.Model(&model.RootCert{})
	for _, opt := range opts {
		db = opt(db)
	}
	count := int64(0)
	db = db.Count(&count)
	err := db.Find(&ops).Error
	return ops, err
}

func (u *HostRepo) SaveCert(cert *model.RootCert) error {
	return global.DB.Save(cert).Error
}

func (u *HostRepo) UpdateCert(id uint, vars map[string]interface{}) error {
	return global.DB.Model(&model.RootCert{}).Where("id = ?", id).Updates(vars).Error
}

func (u *HostRepo) DeleteCert(opts ...DBOption) error {
	db := global.DB
	for _, opt := range opts {
		db = opt(db)
	}
	return db.Delete(&model.RootCert{}).Error
}

func (u *HostRepo) SyncCert(data []model.RootCert) error {
	tx := global.DB.Begin()
	var oldCerts []model.RootCert
	_ = tx.Where("1 = ?", 1).Find(&oldCerts).Error
	oldCertsMap := make(map[string]uint)
	for _, item := range oldCerts {
		oldCertsMap[item.Name] = item.ID
	}
	for _, item := range data {
		if _, ok := oldCertsMap[item.Name]; ok {
			delete(oldCertsMap, item.Name)
			continue
		}
		item.PassPhrase, _ = encrypt.StringEncrypt("<UN-SET>")
		if err := tx.Model(model.RootCert{}).Create(&item).Error; err != nil {
			tx.Rollback()
			return err
		}
	}
	for _, val := range oldCertsMap {
		if err := tx.Where("id = ?", val).Delete(&model.RootCert{}).Error; err != nil {
			tx.Rollback()
			return err
		}
	}
	tx.Commit()
	return nil
}

func (h *HostRepo) ListUsers() ([]string, error) {
	users := make([]string, 0)
	err := global.DB.Model(&model.Host{}).Distinct("user").Where("user <> ?", "").Order("user ASC").Pluck("user", &users).Error
	return users, err
}

// WithHostOrder restricts ordering to known expressions and keeps pagination stable.
func (h *HostRepo) WithHostOrder(field, order string) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		columns := map[string]string{
			"addr":     hostAddressOrder,
			"user":     "hosts.user",
			"port":     "hosts.port",
			"group":    "COALESCE((SELECT name FROM groups WHERE groups.id = hosts.group_id), '')",
			"authMode": "hosts.auth_mode",
		}
		if column, ok := columns[field]; ok && (order == "ascending" || order == "descending") {
			direction := " ASC"
			if order == "descending" {
				direction = " DESC"
			}
			g = g.Order(column + direction)
		}
		return g.Order("hosts.id ASC")
	}
}

// Normalize valid IPv4 addresses to fixed-width octets for numeric ordering.
// Other addresses retain their text order. This runs before LIMIT/OFFSET so
// sorting remains correct across pages.
const hostAddressOrder = `(SELECT CASE
	WHEN printf('%d.%d.%d.%d', a, b, c, d) = hosts.addr
		AND a BETWEEN 0 AND 255 AND b BETWEEN 0 AND 255
		AND c BETWEEN 0 AND 255 AND d BETWEEN 0 AND 255
	THEN printf('%03d.%03d.%03d.%03d', a, b, c, d)
	ELSE hosts.addr END
	FROM (SELECT a, b, CAST(substr(rest, 1, instr(rest, '.') - 1) AS INTEGER) AS c,
		CAST(substr(rest, instr(rest, '.') + 1) AS INTEGER) AS d
		FROM (SELECT a, CAST(substr(rest, 1, instr(rest, '.') - 1) AS INTEGER) AS b,
			substr(rest, instr(rest, '.') + 1) AS rest
			FROM (SELECT CAST(substr(hosts.addr, 1, instr(hosts.addr, '.') - 1) AS INTEGER) AS a,
				substr(hosts.addr, instr(hosts.addr, '.') + 1) AS rest))))`
