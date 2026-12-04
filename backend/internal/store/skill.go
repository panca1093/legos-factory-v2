package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"legos-factory/backend/internal/model"
)

type SkillRepo struct{ DB *sql.DB }

const skillCols = `id, source_id, name, description, plugin, version, path, sha, installed, orphaned, created_at, updated_at`
const sourceCols = `id, kind, ref, name, last_synced_at, last_error, created_at`

func (r *SkillRepo) SaveSource(ctx context.Context, s *model.SkillSource) error {
	_, err := r.DB.ExecContext(ctx, `INSERT INTO skill_sources (`+sourceCols+`) VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, last_synced_at=excluded.last_synced_at, last_error=excluded.last_error`,
		s.ID, s.Kind, s.Ref, s.Name, unixOrNil(s.LastSyncedAt), s.LastError, s.CreatedAt.Unix())
	return err
}

func scanSource(scan rowScanner) (*model.SkillSource, error) {
	var s model.SkillSource
	var synced sql.NullInt64
	var created int64
	if err := scan(&s.ID, &s.Kind, &s.Ref, &s.Name, &synced, &s.LastError, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, model.ErrSkillNotFound
		}
		return nil, err
	}
	if synced.Valid {
		t := time.Unix(synced.Int64, 0)
		s.LastSyncedAt = &t
	}
	s.CreatedAt = time.Unix(created, 0)
	return &s, nil
}

func (r *SkillRepo) GetSource(ctx context.Context, id string) (*model.SkillSource, error) {
	return scanSource(r.DB.QueryRowContext(ctx, `SELECT `+sourceCols+` FROM skill_sources WHERE id = ?`, id).Scan)
}

func (r *SkillRepo) ListSources(ctx context.Context) ([]model.SkillSource, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT `+sourceCols+` FROM skill_sources ORDER BY created_at, rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.SkillSource{}
	for rows.Next() {
		s, err := scanSource(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (r *SkillRepo) DeleteSource(ctx context.Context, id string) error {
	if _, err := r.DB.ExecContext(ctx, `DELETE FROM skills WHERE source_id = ?`, id); err != nil {
		return err
	}
	_, err := r.DB.ExecContext(ctx, `DELETE FROM skill_sources WHERE id = ?`, id)
	return err
}

func (r *SkillRepo) SaveSkill(ctx context.Context, s *model.Skill) error {
	_, err := r.DB.ExecContext(ctx, `INSERT INTO skills (`+skillCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, description=excluded.description, plugin=excluded.plugin, version=excluded.version,
		path=excluded.path, sha=excluded.sha, installed=excluded.installed, orphaned=excluded.orphaned, updated_at=excluded.updated_at`,
		s.ID, s.SourceID, s.Name, s.Description, s.Plugin, s.Version, s.Path, s.SHA, s.Installed, s.Orphaned, s.CreatedAt.Unix(), s.UpdatedAt.Unix())
	return err
}

func scanSkill(scan rowScanner) (*model.Skill, error) {
	var s model.Skill
	var created, updated int64
	if err := scan(&s.ID, &s.SourceID, &s.Name, &s.Description, &s.Plugin, &s.Version, &s.Path, &s.SHA, &s.Installed, &s.Orphaned, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, model.ErrSkillNotFound
		}
		return nil, err
	}
	s.CreatedAt, s.UpdatedAt = time.Unix(created, 0), time.Unix(updated, 0)
	return &s, nil
}

func (r *SkillRepo) GetSkill(ctx context.Context, id string) (*model.Skill, error) {
	return scanSkill(r.DB.QueryRowContext(ctx, `SELECT `+skillCols+` FROM skills WHERE id = ?`, id).Scan)
}

// ListSkills returns every skill, or the skills of one source when sourceID is set.
func (r *SkillRepo) ListSkills(ctx context.Context, sourceID string) ([]model.Skill, error) {
	q, args := `SELECT `+skillCols+` FROM skills`, []any{}
	if sourceID != "" {
		q, args = q+` WHERE source_id = ?`, append(args, sourceID)
	}
	rows, err := r.DB.QueryContext(ctx, q+` ORDER BY created_at, rowid`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Skill{}
	for rows.Next() {
		s, err := scanSkill(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (r *SkillRepo) DeleteSkill(ctx context.Context, id string) error {
	_, err := r.DB.ExecContext(ctx, `DELETE FROM skills WHERE id = ?`, id)
	return err
}

// GetByID loads an agent without its owner; the hub only knows the persona id.
func (r *PersonaRepo) GetByID(ctx context.Context, id string) (*model.Persona, error) {
	return scanPersona(r.DB.QueryRowContext(ctx, `SELECT `+personaCols+` FROM personas WHERE id = ?`, id).Scan)
}

func (r *PersonaRepo) ListAll(ctx context.Context) ([]model.Persona, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT `+personaCols+` FROM personas`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Persona
	for rows.Next() {
		p, err := scanPersona(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}
