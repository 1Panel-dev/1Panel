package dto

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

type PageCronjob struct {
	PageInfo
	Info     string `json:"info"`
	GroupIDs []uint `json:"groupIDs"`
	OrderBy  string `json:"orderBy" validate:"required,oneof=name status createdAt"`
	Order    string `json:"order" validate:"required,oneof=null ascending descending"`
}

type CronjobSpec struct {
	Spec string `json:"spec" validate:"required"`
}

// CronjobURL pairs a URL with its optional User-Agent value.
type CronjobURL struct {
	URL    string `json:"url"`
	Header string `json:"header"`
}

// UnmarshalJSON accepts URL strings submitted by older frontends.
func (item *CronjobURL) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if bytes.Equal(data, []byte("null")) {
		return fmt.Errorf("URL group must not be null")
	}
	if len(data) > 0 && data[0] == '"' {
		var url string
		if err := json.Unmarshal(data, &url); err != nil {
			return err
		}
		*item = CronjobURL{URL: url}
		return nil
	}
	type plain CronjobURL
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*item = CronjobURL(decoded)
	return nil
}

type CronjobOperate struct {
	ID         uint   `json:"id"`
	Name       string `json:"name" validate:"required"`
	Type       string `json:"type" validate:"required"`
	GroupID    uint   `json:"groupID"`
	SpecCustom bool   `json:"specCustom"`
	Spec       string `json:"spec" validate:"required"`

	Executor      string `json:"executor"`
	ScriptMode    string `json:"scriptMode"`
	Script        string `json:"script"`
	Command       string `json:"command"`
	ContainerName string `json:"containerName"`
	User          string `json:"user"`

	ScriptID       uint         `json:"scriptID"`
	AppID          string       `json:"appID"`
	Website        string       `json:"website"`
	ExclusionRules string       `json:"exclusionRules"`
	DBType         string       `json:"dbType"`
	DBName         string       `json:"dbName"`
	URL            string       `json:"url"`
	URLItems       []CronjobURL `json:"urlItems"`
	IsDir          bool         `json:"isDir"`
	SourceDir      string       `json:"sourceDir"`
	SnapshotRule   SnapshotRule `json:"snapshotRule"`

	SourceAccountIDs  string `json:"sourceAccountIDs"`
	DownloadAccountID uint   `json:"downloadAccountID"`
	RetainCopies      int    `json:"retainCopies" validate:"number,min=1"`
	RetryTimes        int    `json:"retryTimes" validate:"number,min=0"`
	Timeout           uint   `json:"timeout" validate:"number,min=1"`
	IgnoreErr         bool   `json:"ignoreErr"`
	CompressType      string `json:"compressType"`
	Secret            string `json:"secret"`
	Args              string `json:"args"`

	AlertCount       uint   `json:"alertCount"`
	AlertTitle       string `json:"alertTitle"`
	AlertMethod      string `json:"alertMethod"`
	AlertTriggerMode string `json:"alertTriggerMode" validate:"omitempty,oneof=failed success both"`

	CleanLogConfig
}

type CleanLogConfig struct {
	Scopes []string `json:"scopes"`
}

type SnapshotRule struct {
	WithImage    bool   `json:"withImage"`
	IgnoreAppIDs []uint `json:"ignoreAppIDs"`
}

type CronjobUpdateStatus struct {
	ID     uint   `json:"id" validate:"required"`
	Status string `json:"status" validate:"required"`
}

type CronjobClean struct {
	IsDelete        bool `json:"isDelete"`
	CleanData       bool `json:"cleanData"`
	CronjobID       uint `json:"cronjobID" validate:"required"`
	CleanRemoteData bool `json:"cleanRemoteData"`
}

type CronjobBatchDelete struct {
	CleanData       bool   `json:"cleanData"`
	CleanRemoteData bool   `json:"cleanRemoteData"`
	IDs             []uint `json:"ids" validate:"required"`
}

type CronjobInfo struct {
	ID         uint   `json:"id"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	GroupID    uint   `json:"groupID"`
	SpecCustom bool   `json:"specCustom"`
	Spec       string `json:"spec"`

	Executor      string `json:"executor"`
	ScriptMode    string `json:"scriptMode"`
	Script        string `json:"script"`
	Command       string `json:"command"`
	ContainerName string `json:"containerName"`
	User          string `json:"user"`

	ScriptID       uint         `json:"scriptID"`
	AppID          string       `json:"appID"`
	Website        string       `json:"website"`
	ExclusionRules string       `json:"exclusionRules"`
	DBType         string       `json:"dbType"`
	DBName         string       `json:"dbName"`
	URL            string       `json:"url"`
	IsDir          bool         `json:"isDir"`
	SourceDir      string       `json:"sourceDir"`
	RetainCopies   int          `json:"retainCopies"`
	RetryTimes     int          `json:"retryTimes"`
	Timeout        uint         `json:"timeout"`
	IgnoreErr      bool         `json:"ignoreErr"`
	SnapshotRule   SnapshotRule `json:"snapshotRule"`

	SourceAccounts    []string `json:"sourceAccounts"`
	DownloadAccount   string   `json:"downloadAccount"`
	SourceAccountIDs  string   `json:"sourceAccountIDs"`
	DownloadAccountID uint     `json:"downloadAccountID"`

	LastRecordStatus string `json:"lastRecordStatus"`
	LastRecordTime   string `json:"lastRecordTime"`
	Status           string `json:"status"`
	CompressType     string `json:"compressType"`
	Secret           string `json:"secret"`
	Args             string `json:"args"`

	AlertCount       uint   `json:"alertCount"`
	AlertTriggerMode string `json:"alertTriggerMode"`
}

type CronjobImport struct {
	Cronjobs []CronjobTrans `json:"cronjobs"`
}
type CronjobTrans struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	GroupID    uint   `json:"groupID"`
	SpecCustom bool   `json:"specCustom"`
	Spec       string `json:"spec"`

	Executor      string       `json:"executor"`
	ScriptMode    string       `json:"scriptMode"`
	Script        string       `json:"script"`
	Command       string       `json:"command"`
	ContainerName string       `json:"containerName"`
	User          string       `json:"user"`
	URL           string       `json:"url"`
	URLItems      []CronjobURL `json:"urlItems"`

	ScriptName              string                `json:"scriptName"`
	Apps                    []TransHelper         `json:"apps"`
	Websites                []string              `json:"websites"`
	WebsiteSelectionVersion int                   `json:"websiteSelectionVersion,omitempty"`
	AllWebsites             bool                  `json:"allWebsites,omitempty"`
	WebsiteGroups           []CronjobWebsiteGroup `json:"websiteGroups,omitempty"`
	DBType                  string                `json:"dbType"`
	DBNames                 []TransHelper         `json:"dbName"`

	ExclusionRules string `json:"exclusionRules"`

	IsDir     bool   `json:"isDir"`
	SourceDir string `json:"sourceDir"`

	RetainCopies uint64              `json:"retainCopies"`
	RetryTimes   uint                `json:"retryTimes"`
	Timeout      uint                `json:"timeout"`
	IgnoreErr    bool                `json:"ignoreErr"`
	SnapshotRule SnapshotTransHelper `json:"snapshotRule"`
	CompressType string              `json:"compressType"`
	Secret       string              `json:"secret"`
	Args         string              `json:"args"`

	SourceAccounts  []string `json:"sourceAccounts"`
	DownloadAccount string   `json:"downloadAccount"`

	AlertCount       uint   `json:"alertCount"`
	AlertTitle       string `json:"alertTitle"`
	AlertMethod      string `json:"alertMethod"`
	AlertTriggerMode string `json:"alertTriggerMode" validate:"omitempty,oneof=failed success both"`
}
type TransHelper struct {
	Name       string `json:"name"`
	DetailName string `json:"detailName"`
}
type SnapshotTransHelper struct {
	WithImage  bool          `json:"withImage"`
	IgnoreApps []TransHelper `json:"ignoreApps"`
}

type ScriptOptions struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

type SearchRecord struct {
	PageInfo
	CronjobID int       `json:"cronjobID"`
	StartTime time.Time `json:"startTime"`
	EndTime   time.Time `json:"endTime"`
	Status    string    `json:"status"`
}

type Record struct {
	SkippedCount uint   `json:"skippedCount"`
	ID           uint   `json:"id"`
	CronjobID    uint   `json:"cronjobID"`
	TaskID       string `json:"taskID"`
	StartTime    string `json:"startTime"`
	Records      string `json:"records"`
	Status       string `json:"status"`
	Message      string `json:"message"`
	TargetPath   string `json:"targetPath"`
	Interval     int    `json:"interval"`
	File         string `json:"file"`
}

// CronjobWebsiteGroup keeps a portable group name and a fallback snapshot.
type CronjobWebsiteGroup struct {
	Name     string   `json:"name"`
	Websites []string `json:"websites"`
}
