package service

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/jinzhu/copier"
)

type GroupService struct{}

type IGroupService interface {
	List(req dto.OperateByType) ([]dto.GroupInfo, error)
	Create(req dto.GroupCreate) error
	Update(req dto.GroupUpdate) error
	Delete(id uint) error
	GetDefault() (model.Group, error)
}

func NewIGroupService() IGroupService {
	return &GroupService{}
}

func (u *GroupService) List(req dto.OperateByType) ([]dto.GroupInfo, error) {
	options := []repo.DBOption{
		repo.WithOrderDesc("is_default"),
		repo.WithOrderDesc("created_at"),
	}
	if len(req.Type) != 0 {
		options = append(options, repo.WithByType(req.Type))
	}
	var (
		groups []model.Group
		err    error
	)
	groups, err = groupRepo.GetList(options...)
	if err != nil {
		return nil, buserr.New("ErrRecordNotFound")
	}
	var dtoUsers []dto.GroupInfo
	for _, group := range groups {
		var item dto.GroupInfo
		if err := copier.Copy(&item, &group); err != nil {
			return nil, buserr.WithDetail("ErrStructTransform", err.Error(), nil)
		}
		dtoUsers = append(dtoUsers, item)
	}
	return dtoUsers, err
}

func (u *GroupService) Create(req dto.GroupCreate) error {
	group, _ := groupRepo.Get(repo.WithByName(req.Name), repo.WithByType(req.Type))
	if group.ID != 0 {
		return buserr.New("ErrRecordExist")
	}
	if err := copier.Copy(&group, &req); err != nil {
		return buserr.WithDetail("ErrStructTransform", err.Error(), nil)
	}
	if err := groupRepo.Create(&group); err != nil {
		return err
	}
	return nil
}

func (u *GroupService) Delete(id uint) error {
	group, _ := groupRepo.Get(repo.WithByID(id))
	if group.ID == 0 {
		return buserr.New("ErrRecordNotFound")
	}
	if group.IsDefault {
		return buserr.New("ErrGroupIsDefault")
	}
	if group.Type == "compose" {
		return deleteComposeGroup(id)
	}
	if group.Type == "website" {
		var jobs []model.Cronjob
		if err := global.DB.Where("type IN ?", []string{"website", "cutWebsiteLog", "websiteStartStop"}).Find(&jobs).Error; err != nil {
			return err
		}
		token := "group:" + strconv.FormatUint(uint64(id), 10)
		for _, job := range jobs {
			for _, selected := range strings.Split(job.Website, ",") {
				if selected == token {
					return fmt.Errorf("website group is used by scheduled task %q", job.Name)
				}
			}
		}
		websites, err := websiteRepo.List(websiteRepo.WithGroupID(group.ID))
		if err != nil {
			return err
		}
		if len(websites) > 0 {
			return buserr.New("ErrGroupIsInWebsiteUse")
		}
	}
	return groupRepo.Delete(repo.WithByID(id))
}

func (u *GroupService) Update(req dto.GroupUpdate) error {
	current, err := groupRepo.Get(repo.WithByID(req.ID))
	if err != nil {
		return err
	}
	groups, err := groupRepo.GetList(repo.WithByType(current.Type), repo.WithByName(req.Name))
	if err != nil {
		return err
	}
	for _, group := range groups {
		if group.ID != req.ID {
			return buserr.New("ErrRecordExist")
		}
	}
	if current.Type == "compose" {
		return updateComposeGroup(req)
	}
	if req.IsDefault {
		if err := groupRepo.CancelDefault(current.Type); err != nil {
			return err
		}
	}
	upMap := make(map[string]interface{})
	upMap["name"] = req.Name
	upMap["is_default"] = req.IsDefault
	return groupRepo.Update(req.ID, upMap)
}

func (u *GroupService) GetDefault() (model.Group, error) {
	return groupRepo.Get(groupRepo.WithByDefault(true))
}
