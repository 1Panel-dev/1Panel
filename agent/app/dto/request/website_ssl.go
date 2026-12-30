package request

import (
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
)

type WebsiteSSLSearch struct {
	dto.PageInfo
	AcmeAccountID string `json:"acmeAccountID"`
	Domain        string `json:"domain"`
	OrderBy       string `json:"orderBy" validate:"omitempty,oneof=created_at updated_at expire_date"`
	Order         string `json:"order" validate:"omitempty,oneof=null ascending descending"`
}

type WebsiteSSLListReq struct {
	AcmeAccountID string `json:"acmeAccountID"`
}

type WebsiteSSLCreate struct {
	PrimaryDomain string `json:"primaryDomain" validate:"required"`
	OtherDomains  string `json:"otherDomains"`
	Provider      string `json:"provider" validate:"required"`
	AcmeAccountID uint   `json:"acmeAccountId" validate:"required"`
	DnsAccountID  uint   `json:"dnsAccountId"`
	AutoRenew     bool   `json:"autoRenew"`
	KeyType       string `json:"keyType"`
	Apply         bool   `json:"apply"`
	PushDir       bool   `json:"pushDir"`
	Dir           string `json:"dir"`
	ID            uint   `json:"id"`
	Description   string `json:"description"`
	DisableCNAME  bool   `json:"disableCNAME"`
	SkipDNS       bool   `json:"skipDNS"`
	Nameserver1   string `json:"nameserver1"`
	Nameserver2   string `json:"nameserver2"`
	ExecShell     bool   `json:"execShell"`
	Shell         string `json:"shell"`
	PushNode      bool   `json:"pushNode"`
	Nodes         string `json:"nodes"`
	IsIp          bool   `json:"isIp"`
}

type WebsiteDNSReq struct {
	AcmeAccountID uint `json:"acmeAccountId"  validate:"required"`
	WebsiteSSLID  uint `json:"websiteSSLId"  validate:"required"`
}

type WebsiteSSLRenew struct {
	SSLID uint `json:"SSLId" validate:"required"`
}

type WebsiteSSLApply struct {
	DenyShell    bool     `json:"-" swaggerignore:"true"`
	ID           uint     `json:"ID" validate:"required"`
	SkipDNSCheck bool     `json:"skipDNSCheck"`
	Nameservers  []string `json:"nameservers"`
}

type WebsiteSSLObtain struct {
	ID         uint `json:"ID" validate:"required"`
	TXTRecords map[string]string
}

type WebsiteAcmeAccountCreate struct {
	Email      string `json:"email" validate:"required"`
	Type       string `json:"type" validate:"required,oneof=letsencrypt zerossl buypass google custom"`
	KeyType    string `json:"keyType" validate:"required,oneof=EC256 EC384 RSA2048 RSA3072 RSA4096 RSA8192"`
	EabKid     string `json:"eabKid"`
	EabHmacKey string `json:"eabHmacKey"`
	UseProxy   bool   `json:"useProxy"`
	CaDirURL   string `json:"caDirURL"`
	UseEAB     bool   `json:"useEAB"`
}

type WebsiteAcmeAccountUpdate struct {
	ID       uint `json:"id" validate:"required"`
	UseProxy bool `json:"useProxy"`
}

type WebsiteDnsAccountSearch struct {
	dto.PageInfo
	SummaryOnly bool `json:"summaryOnly"`
}

type WebsiteDnsAccountCreate struct {
	Name          string            `json:"name" validate:"required"`
	Type          string            `json:"type" validate:"required"`
	Authorization map[string]string `json:"authorization" validate:"required"`
}

type WebsiteDnsAccountUpdate struct {
	ID            uint              `json:"id" validate:"required"`
	Name          string            `json:"name" validate:"required"`
	Type          string            `json:"type" validate:"required"`
	Authorization map[string]string `json:"authorization" validate:"required"`
}

type WebsiteResourceReq struct {
	ID uint `json:"id" validate:"required"`
}

type WebsiteBatchDelReq struct {
	IDs []uint `json:"ids" validate:"required"`
}

type WebsiteSSLUpdate struct {
	DenyShell     bool   `json:"-" swaggerignore:"true"`
	ID            uint   `json:"id" validate:"required"`
	AutoRenew     bool   `json:"autoRenew"`
	Description   string `json:"description"`
	PrimaryDomain string `json:"primaryDomain" validate:"required"`
	OtherDomains  string `json:"otherDomains"`
	Provider      string `json:"provider" validate:"required"`
	AcmeAccountID uint   `json:"acmeAccountId"`
	DnsAccountID  uint   `json:"dnsAccountId"`
	KeyType       string `json:"keyType"`
	Apply         bool   `json:"apply"`
	PushDir       bool   `json:"pushDir"`
	Dir           string `json:"dir"`
	DisableCNAME  bool   `json:"disableCNAME"`
	SkipDNS       bool   `json:"skipDNS"`
	Nameserver1   string `json:"nameserver1"`
	Nameserver2   string `json:"nameserver2"`
	ExecShell     bool   `json:"execShell"`
	Shell         string `json:"shell"`
	PushNode      bool   `json:"pushNode"`
	Nodes         string `json:"nodes"`
}

type WebsiteSSLUpload struct {
	PrivateKey      string `json:"privateKey"`
	Certificate     string `json:"certificate"`
	PrivateKeyPath  string `json:"privateKeyPath"`
	CertificatePath string `json:"certificatePath"`
	Type            string `json:"type" validate:"required,oneof=paste local"`
	SSLID           uint   `json:"sslID"`
	Description     string `json:"description"`
	PushNode        bool   `json:"pushNode"`
	Nodes           string `json:"nodes"`
}

type WebsiteSSLExecute struct {
	UpdatedAt time.Time `json:"updatedAt" validate:"required"`
	ID        uint      `json:"id" validate:"required"`
	PushDir   bool      `json:"pushDir"`
	ExecShell bool      `json:"execShell"`
}

type WebsiteSSLPush struct {
	SyncDir  string `json:"syncDir"`
	ID       uint   `json:"id" validate:"required"`
	PushNode bool   `json:"pushNode"`
	Nodes    string `json:"nodes"`
	TaskID   string `json:"taskID" validate:"required"`
	Sync     bool   `json:"sync"`
}

type WebsiteCASearch struct {
	dto.PageInfo
}

type WebsiteCACreate struct {
	CommonName       string `json:"commonName" validate:"required"`
	Country          string `json:"country" validate:"required"`
	Organization     string `json:"organization" validate:"required"`
	OrganizationUint string `json:"organizationUint"`
	Name             string `json:"name" validate:"required"`
	KeyType          string `json:"keyType" validate:"required,oneof=EC256 EC384 RSA2048 RSA3072 RSA4096 RSA8192"`
	Province         string `json:"province" `
	City             string `json:"city"`
}

type WebsiteCAObtain struct {
	DenyShell   bool   `json:"-" swaggerignore:"true"`
	ID          uint   `json:"id" validate:"required"`
	Domains     string `json:"domains" validate:"required"`
	KeyType     string `json:"keyType" validate:"required,oneof=EC256 EC384 RSA2048 RSA3072 RSA4096 RSA8192"`
	Time        int    `json:"time" validate:"required"`
	Unit        string `json:"unit" validate:"required"`
	PushDir     bool   `json:"pushDir"`
	Dir         string `json:"dir"`
	AutoRenew   bool   `json:"autoRenew"`
	Renew       bool   `json:"renew"`
	SSLID       uint   `json:"sslID"`
	Description string `json:"description"`
	ExecShell   bool   `json:"execShell"`
	Shell       string `json:"shell"`
	PushNode    bool   `json:"pushNode"`
	Nodes       string `json:"nodes"`
}

type WebsiteCARenew struct {
	SSLID uint `json:"SSLID" validate:"required"`
}

type WebsiteSSLFileUpload struct {
	Type        string `json:"type"`
	Description string `json:"description"`
	SSLID       uint64 `json:"sslID"`
	PushNode    bool   `json:"pushNode"`
	Nodes       string `json:"nodes"`
}

type WebsiteCAImport struct {
	Name            string `json:"name" validate:"required,max=128"`
	Type            string `json:"type" validate:"required,oneof=paste local"`
	Certificate     string `json:"certificate" validate:"required_if=Type paste"`
	PrivateKey      string `json:"privateKey" validate:"required_if=Type paste"`
	CertificatePath string `json:"certificatePath" validate:"required_if=Type local"`
	PrivateKeyPath  string `json:"privateKeyPath" validate:"required_if=Type local"`
}
