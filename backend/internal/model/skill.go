package model

import (
	"errors"
	"time"
)

var ErrSkillNotFound = errors.New("skill not found")

const (
	SkillBuiltin     = "builtin"
	SkillFolder      = "folder"
	SkillGit         = "git"
	SkillMarketplace = "marketplace"
	SkillClaudeCode  = "claude_code"
)

type SkillSource struct {
	ID           string
	Kind         string
	Ref          string
	Name         string
	LastSyncedAt *time.Time
	LastError    string
	CreatedAt    time.Time
}

// Skill is one catalog entry; Path is relative to its source's root and the installed copy lives under the data dir.
type Skill struct {
	ID, SourceID, Name, Description, Plugin, Version, Path, SHA string
	Installed, Orphaned                                         bool
	CreatedAt, UpdatedAt                                        time.Time
}
