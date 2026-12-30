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
	"github.com/1Panel-dev/1Panel/agent/utils/dns"
	"github.com/1Panel-dev/1Panel/agent/utils/encrypt"
	"github.com/1Panel-dev/1Panel/agent/utils/ssl"
	"gorm.io/gorm"
)

type WebsiteDnsAccountService struct {
}

type IWebsiteDnsAccountService interface {
	Page(search dto.PageInfo) (int64, []response.WebsiteDnsAccountDTO, error)
	Summary(search dto.PageInfo) (int64, []response.WebsiteDnsAccountDTO, error)
	Create(create request.WebsiteDnsAccountCreate) error
	Update(update request.WebsiteDnsAccountUpdate) error
	Delete(id uint) error
}

func NewIWebsiteDnsAccountService() IWebsiteDnsAccountService {
	return &WebsiteDnsAccountService{}
}

func (w WebsiteDnsAccountService) Summary(search dto.PageInfo) (int64, []response.WebsiteDnsAccountDTO, error) {
	return w.page(search, true)
}

func (w WebsiteDnsAccountService) Page(search dto.PageInfo) (int64, []response.WebsiteDnsAccountDTO, error) {
	return w.page(search, false)
}

func (w WebsiteDnsAccountService) page(search dto.PageInfo, summary bool) (int64, []response.WebsiteDnsAccountDTO, error) {
	opts := []repo.DBOption{repo.WithOrderDesc("created_at"), repo.WithOrderDesc("id")}
	if summary {
		opts = append(opts, func(db *gorm.DB) *gorm.DB { return db.Select("id", "name", "type") })
	}
	total, accounts, err := websiteDnsRepo.Page(search.Page, search.PageSize, opts...)
	if err != nil {
		return 0, nil, err
	}
	rows := make([]response.WebsiteDnsAccountDTO, 0, len(accounts))
	for _, account := range accounts {
		row := response.WebsiteDnsAccountDTO{WebsiteDnsAccount: account, RecordManagement: dns.IsSupported(account.Type)}
		row.WebsiteDnsAccount.Authorization = ""
		// A broken legacy credential must not prevent editing other accounts.
		if !summary {
			row.Authorization = map[string]string{}
			switch ssl.DnsType(account.Type) {
			case ssl.Hurricane:
				// Tokens are write-only.
			case ssl.HuaweiCloud:
				if auth, err := dnsAuthorization(&account); err == nil {
					row.Authorization["accessKey"], row.Authorization["region"] = auth["accessKey"], auth["region"]
				}
			default:
				_ = json.Unmarshal([]byte(account.Authorization), &row.Authorization)
			}
		}
		rows = append(rows, row)
	}
	return total, rows, nil
}

func dnsAuthorization(account *model.WebsiteDnsAccount) (map[string]string, error) {
	plain, err := dnsChallengeAuthorization(account)
	if err != nil {
		return nil, err
	}
	var values map[string]string
	if err = json.Unmarshal([]byte(plain), &values); err != nil {
		return nil, err
	}
	return values, nil
}

func dnsChallengeAuthorization(account *model.WebsiteDnsAccount) (string, error) {
	// Older accounts store JSON directly.
	if (ssl.DnsType(account.Type) == ssl.Hurricane || ssl.DnsType(account.Type) == ssl.HuaweiCloud) &&
		!strings.HasPrefix(strings.TrimSpace(account.Authorization), "{") {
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
	kind := ssl.DnsType(provider)
	switch kind {
	case ssl.HuaweiCloud:
		ak, sk := auth["accessKey"], auth["secretKey"]
		if id != 0 && sk == "" {
			existing, err := websiteDnsRepo.GetFirst(repo.WithByID(id), repo.WithByType(provider))
			if err != nil {
				return err
			}
			old, err := dnsAuthorization(existing)
			if err != nil {
				return err
			}
			if ak != old["accessKey"] {
				return buserr.New("ErrInvalidParams")
			}
			// Do not overwrite a concurrently rotated credential.
			account.UpdatedAt = existing.UpdatedAt
			sk = old["secretKey"]
		}
		if strings.TrimSpace(ak) == "" || strings.TrimSpace(sk) == "" || strings.ContainsAny(ak+sk, "\r\n") {
			return buserr.New("ErrInvalidParams")
		}
		auth = map[string]string{"accessKey": ak, "secretKey": sk, "region": strings.TrimSpace(auth["region"])}
		if _, err := dns.NewClient(provider, auth); err != nil {
			return err
		}
	case ssl.Hurricane:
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
	if kind == ssl.Hurricane || kind == ssl.HuaweiCloud {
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
