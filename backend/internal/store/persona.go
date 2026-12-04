package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"legos-factory/backend/internal/model"
)

type PersonaRepo struct{ DB *sql.DB }

const personaCols = `id, user_id, name, color, soul, template, harness, model, account, permission, mcp_allow, skills, greeting_rank, created_at, updated_at`

func scanPersona(scan rowScanner) (*model.Persona, error) {
	var p model.Persona
	var allow, skills string
	var created, updated int64
	if err := scan(&p.ID, &p.UserID, &p.Name, &p.Color, &p.Soul, &p.Template, &p.Harness, &p.Model, &p.Account, &p.Permission, &allow, &skills, &p.GreetingRank, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, model.ErrPersonaNotFound
		}
		return nil, err
	}
	if err := json.Unmarshal([]byte(allow), &p.MCPAllow); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(skills), &p.Skills); err != nil {
		return nil, err
	}
	if p.MCPAllow == nil {
		p.MCPAllow = []string{}
	}
	if p.Skills == nil {
		p.Skills = []string{}
	}
	p.CreatedAt, p.UpdatedAt = time.Unix(created, 0), time.Unix(updated, 0)
	return &p, nil
}

func personaErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return model.ErrPersonaExists
	}
	return err
}

func (r *PersonaRepo) Create(ctx context.Context, p *model.Persona) error {
	allow, _ := json.Marshal(nonNil(p.MCPAllow))
	skills, _ := json.Marshal(nonNil(p.Skills))
	_, err := r.DB.ExecContext(ctx, `INSERT INTO personas (`+personaCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.UserID, p.Name, p.Color, p.Soul, p.Template, p.Harness, p.Model, p.Account, p.Permission, string(allow), string(skills), p.GreetingRank, p.CreatedAt.Unix(), p.UpdatedAt.Unix())
	return personaErr(err)
}

func (r *PersonaRepo) Get(ctx context.Context, userID, id string) (*model.Persona, error) {
	return scanPersona(r.DB.QueryRowContext(ctx, `SELECT `+personaCols+` FROM personas WHERE id = ? AND user_id = ?`, id, userID).Scan)
}

// List returns the user's personas by greeting rank, then age.
func (r *PersonaRepo) List(ctx context.Context, userID string) ([]model.Persona, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT `+personaCols+` FROM personas WHERE user_id = ? ORDER BY greeting_rank, created_at, rowid`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Persona{}
	for rows.Next() {
		p, err := scanPersona(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (r *PersonaRepo) Update(ctx context.Context, p *model.Persona) error {
	allow, _ := json.Marshal(nonNil(p.MCPAllow))
	skills, _ := json.Marshal(nonNil(p.Skills))
	res, err := r.DB.ExecContext(ctx, `UPDATE personas SET name = ?, color = ?, soul = ?, harness = ?, model = ?, account = ?, permission = ?, mcp_allow = ?, skills = ?, greeting_rank = ?, updated_at = ? WHERE id = ? AND user_id = ?`,
		p.Name, p.Color, p.Soul, p.Harness, p.Model, p.Account, p.Permission, string(allow), string(skills), p.GreetingRank, p.UpdatedAt.Unix(), p.ID, p.UserID)
	if err != nil {
		return personaErr(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrPersonaNotFound
	}
	return nil
}

func (r *PersonaRepo) Delete(ctx context.Context, userID, id string) error {
	res, err := r.DB.ExecContext(ctx, `DELETE FROM personas WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrPersonaNotFound
	}
	return nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
