package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"legos-factory/backend/internal/model"
)

type ChatRepo struct{ DB *sql.DB }

const chatCols = `id, user_id, COALESCE(project_id,''), title, model, persona_id, created_at, updated_at`

func (r *ChatRepo) Create(ctx context.Context, c *model.Chat) error {
	_, err := r.DB.ExecContext(ctx, `INSERT INTO chats (id, user_id, project_id, title, model, persona_id, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?)`,
		c.ID, c.UserID, nullStr(c.ProjectID), c.Title, c.Model, c.PersonaID, c.CreatedAt.Unix(), c.UpdatedAt.Unix())
	return err
}

func scanChat(scan rowScanner) (*model.Chat, error) {
	var c model.Chat
	var created, updated int64
	if err := scan(&c.ID, &c.UserID, &c.ProjectID, &c.Title, &c.Model, &c.PersonaID, &created, &updated); err != nil {
		return nil, err
	}
	c.CreatedAt, c.UpdatedAt = time.Unix(created, 0), time.Unix(updated, 0)
	return &c, nil
}

func (r *ChatRepo) Get(ctx context.Context, id string) (*model.Chat, error) {
	c, err := scanChat(r.DB.QueryRowContext(ctx, `SELECT `+chatCols+` FROM chats WHERE id = ?`, id).Scan)
	if err == sql.ErrNoRows {
		return nil, model.ErrChatNotFound
	}
	return c, err
}

func (r *ChatRepo) List(ctx context.Context, userID string) ([]model.Chat, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT `+chatCols+` FROM chats WHERE user_id = ? ORDER BY updated_at DESC, rowid DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Chat{}
	for rows.Next() {
		c, err := scanChat(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (r *ChatRepo) Update(ctx context.Context, id, title, modelRef string) error {
	_, err := r.DB.ExecContext(ctx, `UPDATE chats SET title = ?, model = ?, updated_at = ? WHERE id = ?`, title, modelRef, time.Now().Unix(), id)
	return err
}

func (r *ChatRepo) SetProject(ctx context.Context, id, projectID string) error {
	_, err := r.DB.ExecContext(ctx, `UPDATE chats SET project_id = ? WHERE id = ?`, nullStr(projectID), id)
	return err
}

func (r *ChatRepo) SetPersona(ctx context.Context, id, personaID string) error {
	_, err := r.DB.ExecContext(ctx, `UPDATE chats SET persona_id = ? WHERE id = ?`, personaID, id)
	return err
}

func (r *ChatRepo) Rename(ctx context.Context, id, title string) error {
	_, err := r.DB.ExecContext(ctx, `UPDATE chats SET title = ? WHERE id = ?`, title, id)
	return err
}

// RenameIf renames only while the title is still from, reporting whether it did.
func (r *ChatRepo) RenameIf(ctx context.Context, id, from, to string) (bool, error) {
	res, err := r.DB.ExecContext(ctx, `UPDATE chats SET title = ? WHERE id = ? AND title = ?`, to, id, from)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (r *ChatRepo) Touch(ctx context.Context, id string) error {
	_, err := r.DB.ExecContext(ctx, `UPDATE chats SET updated_at = ? WHERE id = ?`, time.Now().Unix(), id)
	return err
}

func (r *ChatRepo) Delete(ctx context.Context, id string) error {
	_, err := r.DB.ExecContext(ctx, `DELETE FROM chats WHERE id = ?`, id)
	return err
}

func (r *ChatRepo) AddMessage(ctx context.Context, m *model.ChatMessage) error {
	return addMessage(ctx, r.DB, m)
}

func (r *ChatRepo) Messages(ctx context.Context, chatID string) ([]model.ChatMessage, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT id, chat_id, role, content, attachments, usage, steps, error, persona_id, created_at FROM chat_messages WHERE chat_id = ? ORDER BY id`, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.ChatMessage{}
	for rows.Next() {
		var m model.ChatMessage
		var atts, usage, steps string
		var created int64
		if err := rows.Scan(&m.ID, &m.ChatID, &m.Role, &m.Content, &atts, &usage, &steps, &m.Error, &m.PersonaID, &created); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(atts), &m.Attachments); err != nil {
			return nil, err
		}
		for i := range m.Attachments {
			if m.Attachments[i].Kind == "file" { // text files were stored as "file" before uploads
				m.Attachments[i].Kind = "text"
			}
		}
		if usage != "" {
			m.Usage = &model.ChatUsage{}
			if err := json.Unmarshal([]byte(usage), m.Usage); err != nil {
				return nil, err
			}
		}
		if steps != "" {
			if err := json.Unmarshal([]byte(steps), &m.Steps); err != nil {
				return nil, err
			}
		}
		m.CreatedAt = time.Unix(created, 0)
		out = append(out, m)
	}
	return out, rows.Err()
}
