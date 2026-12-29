package model

type ComposeTemplate struct {
	BaseModel

	Name        string `gorm:"not null;unique" json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

type Compose struct {
	BaseModel

	Name     string `json:"name"`
	Path     string `json:"path"`
	IsPinned bool   `json:"isPinned"`
	GroupID  uint   `gorm:"not null;default:0" json:"groupID"`
}
