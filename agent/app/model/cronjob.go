package model

import (
	"time"
)

type Cronjob struct {
	BaseModel

	Name       string `gorm:"not null" json:"name"`
	Type       string `gorm:"not null" json:"type"`
	GroupID    uint   `json:"groupID"`
	SpecCustom bool   `json:"specCustom"`
	Spec       string `gorm:"not null" json:"spec"`

	Executor      string `json:"executor"`
	Command       string `json:"command"`
	ContainerName string `json:"containerName"`
	ScriptMode    string `json:"scriptMode"`
	Script        string `json:"script"`
	User          string `json:"user"`

	ScriptID       uint   `json:"scriptID"`
	Website        string `json:"website"`
	AppID          string `json:"appID"`
	DBType         string `json:"dbType"`
	DBName         string `json:"dbName"`
	URL            string `json:"url"`
	URLItemsJSON   string `gorm:"column:url_items;type:text" json:"-"`
	IsDir          bool   `json:"isDir"`
	SourceDir      string `json:"sourceDir"`
	SnapshotRule   string `json:"snapshotRule"`
	ExclusionRules string `json:"exclusionRules"`

	SourceAccountIDs  string `json:"sourceAccountIDs"`
	DownloadAccountID uint   `json:"downloadAccountID"`
	RetryTimes        uint   `json:"retryTimes"`
	Timeout           uint   `json:"timeout"`
	IgnoreErr         bool   `json:"ignoreErr"`
	RetainCopies      uint64 `json:"retainCopies"`
	Args              string `json:"args"`

	Status       string       `json:"status"`
	EntryIDs     string       `json:"entryIDs"`
	Records      []JobRecords `json:"records"`
	CompressType string       `json:"compressType"`
	Secret       string       `json:"secret"`

	Config string `json:"config"`
}

type JobRecords struct {
	BaseModel

	CronjobID    uint      `json:"cronjobID"`
	TaskID       string    `json:"taskID"`
	StartTime    time.Time `json:"startTime"`
	Interval     float64   `json:"interval"`
	Records      string    `json:"records"`
	FromLocal    bool      `json:"source"`
	File         string    `json:"file"`
	Status       string    `json:"status"`
	Message      string    `json:"message"`
	SkippedCount uint      `json:"skippedCount" gorm:"default:0"`
}

type ScriptLibrary struct {
	BaseModel
	Name   string `json:"name" gorm:"not null;"`
	Script string `json:"script" gorm:"not null;"`
}
