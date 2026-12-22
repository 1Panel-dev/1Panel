package service

import (
	"encoding/base64"
	"fmt"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/encrypt"
	"github.com/1Panel-dev/1Panel/agent/utils/ssh"
	"github.com/jinzhu/copier"
	"github.com/pkg/errors"
)

type HostService struct{}

type IHostService interface {
	ListUsers() ([]string, error)
	TestLocalConn(id uint) bool
	TestByInfo(req dto.HostConnTest) (bool, error)
	GetHostByID(id uint) (*dto.HostInfo, error)
	SearchForTree(search dto.SearchForTree) ([]dto.HostTree, error)
	SearchWithPage(search dto.HostSearch) (int64, interface{}, error)
	Create(req dto.HostOperate) (*dto.HostInfo, error)
	Update(id uint, upMap map[string]interface{}) (*dto.HostInfo, error)
	BatchUpdateGroup(req dto.BatchHostGroup) error
	Delete(id []uint) error

	PreparePasswordless(req *dto.HostOperate) error
	EncryptHost(itemVal string) (string, error)
}

func NewIHostService() IHostService {
	return &HostService{}
}

func (u *HostService) TestByInfo(req dto.HostConnTest) (bool, error) {
	if req.ConfigurePasswordless {
		if req.AuthMode != "passwordless" || (req.BootstrapAuth != "password" && req.BootstrapAuth != "key") {
			return false, fmt.Errorf("invalid passwordless setup authentication")
		}
		if (req.BootstrapAuth == "password" && req.Password != "") || (req.BootstrapAuth == "key" && req.PrivateKey != "") {
			req.AuthMode = req.BootstrapAuth
		}
	}
	if req.AuthMode == "password" && len(req.Password) != 0 {
		password, err := base64.StdEncoding.DecodeString(req.Password)
		if err != nil {
			return false, nil
		}
		req.Password = string(password)
	}
	if req.AuthMode == "key" && len(req.PrivateKey) != 0 {
		privateKey, err := base64.StdEncoding.DecodeString(req.PrivateKey)
		if err != nil {
			return false, nil
		}
		req.PrivateKey = string(privateKey)
	}
	if req.AuthMode != "passwordless" && len(req.Password) == 0 && len(req.PrivateKey) == 0 {
		host, err := hostRepo.Get(repo.WithByAddr(req.Addr), hostRepo.WithByPort(req.Port))
		if err != nil {
			return false, nil
		}
		req.Password = host.Password
		req.AuthMode = host.AuthMode
		req.PrivateKey = host.PrivateKey
		req.PassPhrase = host.PassPhrase
	}

	var connInfo ssh.ConnInfo
	_ = copier.Copy(&connInfo, &req)
	connInfo.PrivateKey = []byte(req.PrivateKey)
	if len(req.PassPhrase) != 0 {
		connInfo.PassPhrase = []byte(req.PassPhrase)
	}
	client, err := ssh.NewClient(connInfo)
	if err != nil {
		var authErr buserr.BusinessError
		if errors.As(err, &authErr) {
			return false, authErr
		}
		return false, nil
	}
	defer client.Close()
	return true, nil
}

func (u *HostService) TestLocalConn(id uint) bool {
	host, err := hostRepo.Get(repo.WithByID(id))
	if err != nil {
		return false
	}
	var connInfo ssh.ConnInfo
	if err := copier.Copy(&connInfo, &host); err != nil {
		return false
	}
	if len(host.Password) != 0 {
		host.Password, err = encrypt.StringDecrypt(host.Password)
		if err != nil {
			return false
		}
		connInfo.Password = host.Password
	}
	if len(host.PrivateKey) != 0 {
		host.PrivateKey, err = encrypt.StringDecrypt(host.PrivateKey)
		if err != nil {
			return false
		}
		connInfo.PrivateKey = []byte(host.PrivateKey)
	}
	if len(host.PassPhrase) != 0 {
		host.PassPhrase, err = encrypt.StringDecrypt(host.PassPhrase)
		if err != nil {
			return false
		}
		connInfo.PassPhrase = []byte(host.PassPhrase)
	}
	client, err := ssh.NewClient(connInfo)
	if err != nil {
		return false
	}
	defer client.Close()
	return true
}

func (u *HostService) SearchWithPage(req dto.HostSearch) (int64, interface{}, error) {
	var options []repo.DBOption
	if len(req.Info) != 0 {
		options = append(options, hostRepo.WithByInfo(req.Info))
	}
	if req.GroupID != 0 {
		options = append(options, repo.WithByGroupID(req.GroupID))
	}
	if req.UserFilter != "" {
		options = append(options, hostRepo.WithByUser(req.UserFilter))
	}
	options = append(options, hostRepo.WithHostOrder(req.OrderBy, req.Order))
	total, hosts, err := hostRepo.Page(req.Page, req.PageSize, options...)
	if err != nil {
		return 0, nil, err
	}
	var dtoHosts []dto.HostInfo
	for _, host := range hosts {
		var item dto.HostInfo
		if err := copier.Copy(&item, &host); err != nil {
			return 0, nil, buserr.WithDetail("ErrStructTransform", err.Error(), nil)
		}
		group, _ := groupRepo.Get(repo.WithByID(host.GroupID))
		item.GroupBelong = group.Name
		if !item.RememberPassword {
			item.Password = ""
			item.PrivateKey = ""
			item.PassPhrase = ""
		} else {
			if len(host.Password) != 0 {
				item.Password, err = encrypt.StringDecrypt(host.Password)
				if err != nil {
					return 0, nil, err
				}
			}
			if len(host.PrivateKey) != 0 {
				item.PrivateKey, err = encrypt.StringDecrypt(host.PrivateKey)
				if err != nil {
					return 0, nil, err
				}
			}
			if len(host.PassPhrase) != 0 {
				item.PassPhrase, err = encrypt.StringDecrypt(host.PassPhrase)
				if err != nil {
					return 0, nil, err
				}
			}
		}
		dtoHosts = append(dtoHosts, item)
	}
	return total, dtoHosts, err
}

func (u *HostService) SearchForTree(search dto.SearchForTree) ([]dto.HostTree, error) {
	hosts, err := hostRepo.GetList(hostRepo.WithByInfo(search.Info))
	if err != nil {
		return nil, err
	}
	groups, err := groupRepo.GetList(repo.WithByType("host"))
	if err != nil {
		return nil, err
	}
	var datas []dto.HostTree
	for _, group := range groups {
		var data dto.HostTree
		data.ID = group.ID + 10000
		data.Label = group.Name
		for _, host := range hosts {
			label := fmt.Sprintf("%s@%s:%d", host.User, host.Addr, host.Port)
			if len(host.Name) != 0 {
				label = fmt.Sprintf("%s - %s@%s:%d", host.Name, host.User, host.Addr, host.Port)
			}
			if host.GroupID == group.ID {
				data.Children = append(data.Children, dto.TreeChild{ID: host.ID, Label: label})
			}
		}
		if len(data.Children) != 0 {
			datas = append(datas, data)
		}
	}
	return datas, err
}

func (u *HostService) GetHostByID(id uint) (*dto.HostInfo, error) {
	var item dto.HostInfo
	host, _ := hostRepo.Get(repo.WithByID(id))
	if host.ID == 0 {
		return nil, buserr.New("ErrRecordNotFound")
	}
	if err := copier.Copy(&item, &host); err != nil {
		return nil, buserr.WithDetail("ErrStructTransform", err.Error(), nil)
	}
	if !item.RememberPassword {
		item.Password = ""
		item.PrivateKey = ""
		item.PassPhrase = ""
		return &item, nil
	}
	var err error
	if len(host.Password) != 0 {
		item.Password, err = encrypt.StringDecrypt(host.Password)
		if err != nil {
			return nil, err
		}
	}
	if len(host.PrivateKey) != 0 {
		item.PrivateKey, err = encrypt.StringDecrypt(host.PrivateKey)
		if err != nil {
			return nil, err
		}
	}
	if len(host.PassPhrase) != 0 {
		item.PassPhrase, err = encrypt.StringDecrypt(host.PassPhrase)
		if err != nil {
			return nil, err
		}
	}
	return &item, err
}

func (u *HostService) Create(req dto.HostOperate) (*dto.HostInfo, error) {
	hostItem, _ := hostRepo.Get(repo.WithByAddr(req.Addr), hostRepo.WithByUser(req.User), hostRepo.WithByPort(req.Port))
	if hostItem.ID != 0 {
		return nil, buserr.New("ErrRecordExist")
	}

	var err error
	if len(req.Password) != 0 && req.AuthMode == "password" {
		req.Password, err = u.EncryptHost(req.Password)
		if err != nil {
			return nil, err
		}
		req.PrivateKey = ""
		req.PassPhrase = ""
	}
	if len(req.PrivateKey) != 0 && req.AuthMode == "key" {
		req.PrivateKey, err = u.EncryptHost(req.PrivateKey)
		if err != nil {
			return nil, err
		}
		if len(req.PassPhrase) != 0 {
			req.PassPhrase, err = encrypt.StringEncrypt(req.PassPhrase)
			if err != nil {
				return nil, err
			}
		}
		req.Password = ""
	}
	if req.AuthMode == "passwordless" {
		if err := u.PreparePasswordless(&req); err != nil {
			return nil, err
		}
	}
	var host model.Host
	if err := copier.Copy(&host, &req); err != nil {
		return nil, buserr.WithDetail("ErrStructTransform", err.Error(), nil)
	}
	if req.GroupID == 0 {
		group, err := groupRepo.Get(repo.WithByType("host"), groupRepo.WithByDefault(true))
		if err != nil {
			return nil, errors.New("get default group failed")
		}
		host.GroupID = group.ID
		req.GroupID = group.ID
	}

	if err := hostRepo.Create(&host); err != nil {
		return nil, err
	}
	var hostinfo dto.HostInfo
	if err := copier.Copy(&hostinfo, &host); err != nil {
		return nil, buserr.WithDetail("ErrStructTransform", err.Error(), nil)
	}
	return &hostinfo, nil
}

func (u *HostService) BatchUpdateGroup(req dto.BatchHostGroup) error {
	if _, err := groupRepo.Get(repo.WithByID(req.GroupID), repo.WithByType("host")); err != nil {
		return err
	}
	return hostRepo.BatchUpdateGroup(req.IDs, req.GroupID)
}

func (u *HostService) Delete(ids []uint) error {
	for _, id := range ids {
		host, _ := hostRepo.Get(repo.WithByID(id))
		if host.ID == 0 {
			return buserr.New("ErrRecordNotFound")
		}
		if err := hostRepo.Delete(repo.WithByID(id)); err != nil {
			return err
		}
	}
	return nil
}

func (u *HostService) Update(id uint, upMap map[string]interface{}) (*dto.HostInfo, error) {
	if err := hostRepo.Update(id, upMap); err != nil {
		return nil, err
	}
	hostItem, _ := hostRepo.Get(repo.WithByID(id))
	var hostinfo dto.HostInfo
	if err := copier.Copy(&hostinfo, &hostItem); err != nil {
		return nil, buserr.WithDetail("ErrStructTransform", err.Error(), nil)
	}
	return &hostinfo, nil
}

func (u *HostService) EncryptHost(itemVal string) (string, error) {
	privateKey, err := base64.StdEncoding.DecodeString(itemVal)
	if err != nil {
		return "", err
	}
	keyItem, err := encrypt.StringEncrypt(string(privateKey))
	return keyItem, err
}

func (u *HostService) PreparePasswordless(req *dto.HostOperate) error {
	info := ssh.ConnInfo{Addr: req.Addr, Port: int(req.Port), User: req.User, AuthMode: req.AuthMode}
	if !req.ConfigurePasswordless {
		client, err := ssh.NewClient(info)
		if err != nil {
			return err
		}
		client.Close()
		req.Password, req.PrivateKey, req.PassPhrase = "", "", ""
		return nil
	}
	if !global.IsMaster {
		return fmt.Errorf("remote passwordless SSH must be configured on the master node")
	}
	password, err := base64.StdEncoding.DecodeString(req.Password)
	if err != nil {
		return err
	}
	privateKey, err := base64.StdEncoding.DecodeString(req.PrivateKey)
	if err != nil {
		return err
	}
	info.AuthMode = req.BootstrapAuth
	info.Password = string(password)
	info.PrivateKey = privateKey
	info.PassPhrase = []byte(req.PassPhrase)
	if err := ssh.ConfigurePasswordless(info); err != nil {
		return err
	}
	req.Password, req.PrivateKey, req.PassPhrase = "", "", ""
	return nil
}

func GetHostInfo(id uint) (*model.Host, error) {
	host, err := hostRepo.Get(repo.WithByID(id))
	if err != nil {
		return nil, buserr.New("ErrRecordNotFound")
	}
	if len(host.Password) != 0 {
		host.Password, err = encrypt.StringDecrypt(host.Password)
		if err != nil {
			return nil, err
		}
	}
	if len(host.PrivateKey) != 0 {
		host.PrivateKey, err = encrypt.StringDecrypt(host.PrivateKey)
		if err != nil {
			return nil, err
		}
	}
	if len(host.PassPhrase) != 0 {
		host.PassPhrase, err = encrypt.StringDecrypt(host.PassPhrase)
		if err != nil {
			return nil, err
		}
	}
	return &host, err
}

func (u *HostService) ListUsers() ([]string, error) {
	return hostRepo.ListUsers()
}
