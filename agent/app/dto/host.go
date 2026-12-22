package dto

import "time"

type BatchHostGroup struct {
	IDs     []uint `json:"ids" validate:"required,min=1,dive,gt=0"`
	GroupID uint   `json:"groupID" validate:"required"`
}

type HostOperate struct {
	ConfigurePasswordless bool   `json:"configurePasswordless"`
	BootstrapAuth         string `json:"bootstrapAuth" validate:"required_if=ConfigurePasswordless true,omitempty,oneof=password key"`
	ID                    uint   `json:"id"`
	GroupID               uint   `json:"groupID"`
	Name                  string `json:"name"`
	Addr                  string `json:"addr" validate:"required"`
	Port                  uint   `json:"port" validate:"required,number,max=65535,min=1"`
	User                  string `json:"user" validate:"required"`
	AuthMode              string `json:"authMode" validate:"oneof=password key passwordless"`
	Password              string `json:"password"`
	PrivateKey            string `json:"privateKey"`
	PassPhrase            string `json:"passPhrase"`
	RememberPassword      bool   `json:"rememberPassword"`

	Description string `json:"description"`
}

type HostConnTest struct {
	ConfigurePasswordless bool   `json:"configurePasswordless"`
	BootstrapAuth         string `json:"bootstrapAuth" validate:"required_if=ConfigurePasswordless true,omitempty,oneof=password key"`
	Addr                  string `json:"addr" validate:"required"`
	Port                  uint   `json:"port" validate:"required,number,max=65535,min=1"`
	User                  string `json:"user" validate:"required"`
	AuthMode              string `json:"authMode" validate:"oneof=password key passwordless"`
	Password              string `json:"password"`
	PrivateKey            string `json:"privateKey"`
	PassPhrase            string `json:"passPhrase"`
}

type HostSearch struct {
	SearchPageWithGroup
	OrderBy    string `json:"orderBy" validate:"omitempty,oneof=addr user port group authMode"`
	Order      string `json:"order" validate:"omitempty,oneof=ascending descending"`
	UserFilter string `json:"userFilter"`
}

type SearchForTree struct {
	Info string `json:"info"`
}

type HostInfo struct {
	ID               uint      `json:"id"`
	CreatedAt        time.Time `json:"createdAt"`
	GroupID          uint      `json:"groupID"`
	GroupBelong      string    `json:"groupBelong"`
	Name             string    `json:"name"`
	Addr             string    `json:"addr"`
	Port             uint      `json:"port"`
	User             string    `json:"user"`
	AuthMode         string    `json:"authMode"`
	Password         string    `json:"password"`
	PrivateKey       string    `json:"privateKey"`
	PassPhrase       string    `json:"passPhrase"`
	RememberPassword bool      `json:"rememberPassword"`

	Description string `json:"description"`
}

type HostTree struct {
	ID       uint        `json:"id"`
	Label    string      `json:"label"`
	Children []TreeChild `json:"children"`
}

type TreeChild struct {
	ID    uint   `json:"id"`
	Label string `json:"label"`
}
