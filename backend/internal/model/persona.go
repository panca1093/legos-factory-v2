package model

import (
	"errors"
	"time"
)

var ErrPersonaNotFound = errors.New("agent not found")

// ErrPersonaExists means the user already has an agent with that name.
var ErrPersonaExists = errors.New("an agent with this name already exists")

// Persona is an agent the user talks to: a soul run on a harness with a permission level.
// "agent" already names a harness in this codebase, hence the name.
type Persona struct {
	ID           string    `json:"id"`
	UserID       string    `json:"-"`
	Name         string    `json:"name"`
	Color        string    `json:"color"`
	Soul         string    `json:"soul"`
	Template     string    `json:"template"`
	Harness      string    `json:"harness"`
	Model        string    `json:"model"`
	Account      string    `json:"account"`    // agent account id of the harness; "" = the harness's default account
	Permission   string    `json:"permission"` // full | edits | ask
	MCPAllow     []string  `json:"mcp_allow"`
	Skills       []string  `json:"skills"`
	GreetingRank int       `json:"greeting_rank"`
	Status       string    `json:"status"` // working | waiting | ready; computed, never stored
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}
