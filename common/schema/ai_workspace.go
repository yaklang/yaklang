package schema

import (
	"encoding/json"
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// AIWorkSpace is a named set of local directories that is exposed to AI agents
// as their working space. It only stores directory references: deleting a
// workspace removes the row and must never delete files on disk.
type AIWorkSpace struct {
	gorm.Model

	Name string `json:"name" gorm:"unique_index;not null"`
	// Directories is a JSON-encoded []string. Keeping it as text avoids an
	// additional join table while the workspace is only an agent hint. The first
	// directory is primary; an empty list leaves sessions using their own workdir.
	// Callers must preserve the order.
	Directories string `json:"directories" gorm:"type:text;not null"`
}

func (a *AIWorkSpace) TableName() string {
	return "ai_workspaces_v1"
}

func (a *AIWorkSpace) AfterCreate(tx *gorm.DB) error {
	NotifyAIWorkSpaceChanged()
	return nil
}

func (a *AIWorkSpace) AfterUpdate(tx *gorm.DB) error {
	NotifyAIWorkSpaceChanged()
	return nil
}

func (a *AIWorkSpace) AfterDelete(tx *gorm.DB) error {
	NotifyAIWorkSpaceChanged()
	return nil
}

// GetDirectories decodes the stored directory list.
func (a *AIWorkSpace) GetDirectories() []string {
	if a == nil {
		return nil
	}
	raw := strings.TrimSpace(a.Directories)
	if raw == "" {
		return nil
	}

	var directories []string
	if err := json.Unmarshal([]byte(raw), &directories); err != nil {
		return nil
	}
	return directories
}

// GetPrimaryDirectory exposes the primary directory without a second persisted
// source of truth. Existing workspaces already store their primary path first.
func (a *AIWorkSpace) GetPrimaryDirectory() string {
	for _, directory := range a.GetDirectories() {
		if directory = strings.TrimSpace(directory); directory != "" {
			return directory
		}
	}
	return ""
}

func (a *AIWorkSpace) SetDirectories(directories []string) {
	if a == nil {
		return
	}
	if directories == nil {
		directories = []string{}
	}
	encoded, err := json.Marshal(directories)
	if err != nil {
		a.Directories = "[]"
		return
	}
	a.Directories = string(encoded)
}

func (a *AIWorkSpace) ToGRPC() *ypb.AIWorkSpace {
	if a == nil {
		return nil
	}
	return &ypb.AIWorkSpace{
		Id:          int64(a.ID),
		Name:        a.Name,
		Directories: a.GetDirectories(),
		CreatedAt:   a.CreatedAt.Unix(),
		UpdatedAt:   a.UpdatedAt.Unix(),
	}
}

func GRPC2AIWorkSpace(workspace *ypb.AIWorkSpace) *AIWorkSpace {
	if workspace == nil {
		return nil
	}
	result := &AIWorkSpace{
		Name: workspace.GetName(),
	}
	result.SetDirectories(workspace.GetDirectories())
	return result
}
