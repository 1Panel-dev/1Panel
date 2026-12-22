package dto

import "time"

type PostgresqlDBSearch struct {
	PageInfo
	Info     string `json:"info"`
	Database string `json:"database" validate:"required"`
	OrderBy  string `json:"orderBy" validate:"required,oneof=name createdAt"`
	Order    string `json:"order" validate:"required,oneof=null ascending descending"`
}

type PostgresqlDBInfo struct {
	ID             uint      `json:"id"`
	CreatedAt      time.Time `json:"createdAt"`
	Name           string    `json:"name"`
	From           string    `json:"from"`
	PostgresqlName string    `json:"postgresqlName"`
	Format         string    `json:"format"`
	Username       string    `json:"username"`
	Password       string    `json:"password"`
	SuperUser      bool      `json:"superUser"`
	IsDelete       bool      `json:"isDelete"`
	Description    string    `json:"description"`
}

type PostgresqlOption struct {
	ID       uint   `json:"id"`
	From     string `json:"from"`
	Type     string `json:"type"`
	Database string `json:"database"`
	Name     string `json:"name"`
}

type PostgresqlDBCreate struct {
	ExistingUser bool   `json:"existingUser"`
	Name         string `json:"name" validate:"required"`
	From         string `json:"from" validate:"required,oneof=local remote"`
	Database     string `json:"database" validate:"required"`
	Format       string `json:"format"`
	Username     string `json:"username"`
	Password     string `json:"password"`
	SuperUser    bool   `json:"superUser"`
	Description  string `json:"description"`
}

type PostgresqlBindUser struct {
	Name      string `json:"name" validate:"required"`
	Database  string `json:"database" validate:"required"`
	Username  string `json:"username" validate:"required"`
	Password  string `json:"password" validate:"required"`
	SuperUser bool   `json:"superUser"`
}

type PostgresqlPrivileges struct {
	Name      string `json:"name" validate:"required"`
	Database  string `json:"database" validate:"required"`
	Username  string `json:"username" validate:"required"`
	SuperUser bool   `json:"superUser"`
}

type PostgresqlLoadDB struct {
	From     string `json:"from" validate:"required,oneof=local remote"`
	Type     string `json:"type" validate:"required,oneof=postgresql pgvector postgresql-cluster"`
	Database string `json:"database" validate:"required"`
}

type PostgresqlDBDeleteCheck struct {
	ID       uint   `json:"id" validate:"required"`
	Type     string `json:"type" validate:"required,oneof=postgresql pgvector postgresql-cluster"`
	Database string `json:"database" validate:"required"`
}

type PostgresqlDBDelete struct {
	ID           uint   `json:"id" validate:"required"`
	Type         string `json:"type" validate:"required,oneof=postgresql pgvector postgresql-cluster"`
	Database     string `json:"database" validate:"required"`
	ForceDelete  bool   `json:"forceDelete"`
	DeleteBackup bool   `json:"deleteBackup"`
}

type PostgresqlUserSearch struct {
	Database string `json:"database" validate:"required"`
}

type PostgresqlUser struct {
	Username    string   `json:"username"`
	Password    string   `json:"password"`
	Description string   `json:"description"`
	SuperUser   bool     `json:"superUser"`
	Protected   bool     `json:"protected"`
	Databases   []string `json:"databases"`
}

type PostgresqlUserCreate struct {
	Database    string `json:"database" validate:"required"`
	Username    string `json:"username" validate:"required"`
	Password    string `json:"password" validate:"required"`
	Description string `json:"description"`
	SuperUser   bool   `json:"superUser"`
}

type PostgresqlUserUpdate struct {
	Database    string `json:"database" validate:"required"`
	Username    string `json:"username" validate:"required"`
	Description string `json:"description"`
	SuperUser   bool   `json:"superUser"`
}

type PostgresqlUserPassword struct {
	Database string `json:"database" validate:"required"`
	Username string `json:"username" validate:"required"`
	Password string `json:"password" validate:"required"`
}

type PostgresqlUserDelete struct {
	Database string `json:"database" validate:"required"`
	Username string `json:"username" validate:"required"`
}

type PostgresqlUserGrant struct {
	Database string `json:"database" validate:"required"`
	Name     string `json:"name" validate:"required"`
	Username string `json:"username" validate:"required"`
}
