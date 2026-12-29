package service

import (
	"errors"
	"strings"
	"sync"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/global"
	"gorm.io/gorm"
)

// Project names have no unique index; pins, groups and paths share a record.
var composeMetadataMu sync.Mutex

func composeTransaction(fn func(*gorm.DB) error) error {
	composeMetadataMu.Lock()
	defer composeMetadataMu.Unlock()
	return global.DB.Transaction(fn)
}

func composeGroupID(tx *gorm.DB, id uint) (uint, error) {
	var group model.Group
	query := tx.Where("type = ?", "compose")
	if id == 0 {
		query = query.Where("is_default = ?", true)
	} else {
		query = query.Where("id = ?", id)
	}
	if err := query.First(&group).Error; err != nil {
		return 0, err
	}
	return group.ID, nil
}

func saveComposeRecord(name, composePath string, groupID uint) error {
	return composeTransaction(func(tx *gorm.DB) error {
		var record model.Compose
		if err := tx.Where("name = ?", name).Find(&record).Error; err != nil {
			return err
		}
		inherited := groupID == 0 && record.GroupID != 0
		if inherited {
			groupID = record.GroupID
		}
		id, err := composeGroupID(tx, groupID)
		if inherited && errors.Is(err, gorm.ErrRecordNotFound) {
			id, err = composeGroupID(tx, 0)
		}
		if err != nil {
			return err
		}
		if record.ID == 0 {
			return tx.Create(&model.Compose{Name: name, Path: composePath, GroupID: id}).Error
		}
		return tx.Model(&model.Compose{}).Where("name = ?", name).Updates(map[string]any{"path": composePath, "group_id": id}).Error
	})
}

func (u *ContainerService) ComposeGroup(req dto.ComposeGroup) error {
	if req.GroupID == 0 || len(req.Names) == 0 {
		return buserr.New("ErrInvalidParams")
	}
	containers, err := listComposeContainers()
	if err != nil {
		return err
	}
	projects := make(map[string]bool, len(containers))
	for _, item := range containers {
		projects[item.Labels[composeProjectLabel]] = true
	}
	return updateComposeMetadata(req.Names, req.GroupID, nil, projects)
}

func (u *ContainerService) ComposePin(req dto.ComposePin) error {
	return updateComposeMetadata([]string{req.Name}, 0, &req.IsPinned, nil)
}

func updateComposeMetadata(names []string, groupID uint, pin *bool, projects map[string]bool) error {
	return composeTransaction(func(tx *gorm.DB) error {
		if pin == nil {
			if _, err := composeGroupID(tx, groupID); err != nil {
				return err
			}
		}
		var records []model.Compose
		if err := tx.Where("name IN ?", names).Find(&records).Error; err != nil {
			return err
		}
		existing := make(map[string]bool, len(records))
		for _, r := range records {
			existing[r.Name] = true
			if pin == nil && r.Path != "" {
				projects[r.Name] = true
			}
		}
		var create []model.Compose
		for _, name := range names {
			if strings.TrimSpace(name) == "" || (pin == nil && !projects[name]) {
				return buserr.New("ErrRecordNotFound")
			}
			if existing[name] || (pin != nil && !*pin) {
				continue
			}
			existing[name] = true
			create = append(create, model.Compose{Name: name, IsPinned: pin != nil, GroupID: groupID})
		}
		if len(records) > 0 {
			query := tx.Model(&model.Compose{}).Where("name IN ?", names)
			if pin == nil {
				if err := query.Update("group_id", groupID).Error; err != nil {
					return err
				}
			} else {
				if err := query.Update("is_pinned", *pin).Error; err != nil {
					return err
				}
				if !*pin {
					return tx.Where("name IN ? AND path = '' AND group_id = 0 AND is_pinned = ?", names, false).Delete(&model.Compose{}).Error
				}
			}
		}
		if len(create) > 0 {
			return tx.CreateInBatches(&create, 100).Error
		}
		return nil
	})
}

func deleteComposeGroup(id uint) error {
	return composeTransaction(func(tx *gorm.DB) error {
		var group model.Group
		if err := tx.Where("type = ? AND id = ?", "compose", id).First(&group).Error; err != nil {
			return err
		}
		if group.IsDefault {
			return buserr.New("ErrGroupIsDefault")
		}
		fallback, err := composeGroupID(tx, 0)
		if err != nil {
			return err
		}
		if err := tx.Model(&model.Compose{}).Where("group_id = ?", id).Update("group_id", fallback).Error; err != nil {
			return err
		}
		return tx.Delete(&group).Error
	})
}

func updateComposeGroup(req dto.GroupUpdate) error {
	return composeTransaction(func(tx *gorm.DB) error {
		var current model.Group
		if err := tx.Where("id = ? AND type = ?", req.ID, "compose").First(&current).Error; err != nil {
			return err
		}
		if current.IsDefault && !req.IsDefault {
			return buserr.New("ErrGroupIsDefault")
		}
		if req.IsDefault && !current.IsDefault {
			if err := tx.Model(&model.Group{}).Where("type = ? AND is_default = ?", "compose", true).Update("is_default", false).Error; err != nil {
				return err
			}
		}
		return tx.Model(&current).Updates(map[string]any{"name": req.Name, "is_default": req.IsDefault}).Error
	})
}
