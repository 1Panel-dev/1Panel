package service

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/dto/response"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/utils/encrypt"
	"github.com/1Panel-dev/1Panel/agent/utils/ssl"
	"gorm.io/gorm"
)

type WebsiteDnsAccountService struct {
}

type IWebsiteDnsAccountService interface {
	Page(search dto.PageInfo) (int64, []response.WebsiteDnsAccountDTO, error)
	Create(create request.WebsiteDnsAccountCreate) error
	Update(update request.WebsiteDnsAccountUpdate) error
	Delete(id uint) error
}

func NewIWebsiteDnsAccountService() IWebsiteDnsAccountService {
	return &WebsiteDnsAccountService{}
}

func (w WebsiteDnsAccountService) Page(search dto.PageInfo) (int64, []response.WebsiteDnsAccountDTO, error) {
	total, accounts, err := websiteDnsRepo.Page(search.Page, search.PageSize, repo.WithOrderDesc("created_at"))
	var accountDTOs []response.WebsiteDnsAccountDTO
	for _, account := range accounts {
		auth := make(map[string]string)
		if ssl.DnsType(account.Type) != ssl.Hurricane {
			_ = json.Unmarshal([]byte(account.Authorization), &auth)
		}
		account.Authorization = ""
		accountDTOs = append(accountDTOs, response.WebsiteDnsAccountDTO{
			WebsiteDnsAccount: account,
			Authorization:     auth,
		})
	}
	return total, accountDTOs, err
}

func dnsChallengeAuthorization(account *model.WebsiteDnsAccount) (string, error) {
	// Older accounts store JSON directly.
	if ssl.DnsType(account.Type) == ssl.Hurricane && !strings.HasPrefix(account.Authorization, "{") {
		return encrypt.StringDecrypt(account.Authorization)
	}
	return account.Authorization, nil
}

func (w WebsiteDnsAccountService) Create(create request.WebsiteDnsAccountCreate) error {
	return w.save(0, create.Name, create.Type, create.Authorization)
}

func (w WebsiteDnsAccountService) Update(update request.WebsiteDnsAccountUpdate) error {
	if update.ID == 0 {
		return buserr.New("ErrInvalidParams")
	}
	return w.save(update.ID, update.Name, update.Type, update.Authorization)
}

func (w WebsiteDnsAccountService) save(id uint, name, provider string, auth map[string]string) error {
	_, err := websiteDnsRepo.GetFirst(repo.WithByName(name), repo.WithByNOTID(id))
	if err == nil {
		return buserr.New("ErrNameIsExist")
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	account := model.WebsiteDnsAccount{BaseModel: model.BaseModel{ID: id}, Name: name, Type: provider}
	hurricane := ssl.DnsType(provider) == ssl.Hurricane
	if hurricane {
		token := auth["token"]
		if id != 0 && token == "" {
			return websiteDnsRepo.Update(account)
		}
		if _, err := ssl.HurricaneCredentials(token); err != nil {
			return err
		}
		auth = map[string]string{"token": token}
	}
	data, err := json.Marshal(auth)
	if err != nil {
		return err
	}
	account.Authorization = string(data)
	if hurricane {
		account.Authorization, err = encrypt.StringEncrypt(account.Authorization)
		if err != nil {
			return err
		}
	}
	if id == 0 {
		return websiteDnsRepo.Create(account)
	}
	return websiteDnsRepo.Update(account)
}

func (w WebsiteDnsAccountService) Delete(id uint) error {
	if ssls, _ := websiteSSLRepo.List(websiteSSLRepo.WithByDnsAccountId(id)); len(ssls) > 0 {
		return buserr.New("ErrAccountCannotDelete")
	}
	return websiteDnsRepo.DeleteBy(repo.WithByID(id))
}
