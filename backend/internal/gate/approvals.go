package gate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

var ErrNotPending = errors.New("gate: approval is not pending")

type Approval struct {
	ID, DeliveryID, ThreadID, PersonaID, Action, Server, Tool, Input string
	Class                                                            Class
	Reason                                                           string
	TaintSources                                                     []string
	State                                                            string // pending|approved|denied|expired
	DecidedAt                                                        *time.Time
	CreatedAt                                                        time.Time
}

type Approvals struct {
	DB    *sql.DB
	Now   func() time.Time
	NewID func() string
}

func (a *Approvals) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *Approvals) Create(ctx context.Context, ap *Approval) error {
	if ap.ID == "" {
		if a.NewID != nil {
			ap.ID = a.NewID()
		} else {
			ap.ID = uuid.NewString()[:12]
		}
	}
	ap.State = "pending"
	ap.DecidedAt = nil
	ap.CreatedAt = a.now()
	if ap.TaintSources == nil {
		ap.TaintSources = []string{}
	}
	sources, _ := json.Marshal(ap.TaintSources)
	_, err := a.DB.ExecContext(ctx, `INSERT INTO approvals(id, delivery_id, thread_id, persona_id, action, server, tool, input, class, reason, taint_sources, state, created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		ap.ID, ap.DeliveryID, ap.ThreadID, ap.PersonaID, ap.Action, ap.Server, ap.Tool, ap.Input, string(ap.Class), ap.Reason, string(sources), ap.State, ap.CreatedAt.Unix())
	return err
}

func (a *Approvals) settle(ctx context.Context, id, state string) error {
	res, err := a.DB.ExecContext(ctx, `UPDATE approvals SET state = ?, decided_at = ? WHERE id = ? AND state = 'pending'`, state, a.now().Unix(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotPending
	}
	return nil
}

func (a *Approvals) Decide(ctx context.Context, id string, approved bool) error {
	if approved {
		return a.settle(ctx, id, "approved")
	}
	return a.settle(ctx, id, "denied")
}

func (a *Approvals) Expire(ctx context.Context, id string) error {
	return a.settle(ctx, id, "expired")
}

func (a *Approvals) PendingByThread(ctx context.Context, threadIDs []string) (map[string]int, error) {
	out := map[string]int{}
	if len(threadIDs) == 0 {
		return out, nil
	}
	args := make([]any, len(threadIDs))
	for i, id := range threadIDs {
		args[i] = id
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT thread_id, COUNT(*) FROM approvals WHERE state = 'pending' AND thread_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")+`) GROUP BY thread_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

func (a *Approvals) Thread(ctx context.Context, threadID string) ([]Approval, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT id, delivery_id, thread_id, persona_id, action, server, tool, input, class, reason, taint_sources, state, decided_at, created_at FROM approvals WHERE thread_id = ? ORDER BY created_at DESC, rowid DESC`, threadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Approval{}
	for rows.Next() {
		var ap Approval
		var class, sources string
		var decided sql.NullInt64
		var created int64
		if err := rows.Scan(&ap.ID, &ap.DeliveryID, &ap.ThreadID, &ap.PersonaID, &ap.Action, &ap.Server, &ap.Tool, &ap.Input, &class, &ap.Reason, &sources, &ap.State, &decided, &created); err != nil {
			return nil, err
		}
		ap.Class = Class(class)
		ap.TaintSources = []string{}
		_ = json.Unmarshal([]byte(sources), &ap.TaintSources)
		if decided.Valid {
			t := time.Unix(decided.Int64, 0)
			ap.DecidedAt = &t
		}
		ap.CreatedAt = time.Unix(created, 0)
		out = append(out, ap)
	}
	return out, rows.Err()
}

func (a *Approvals) PendingByPersona(ctx context.Context, personaIDs []string) (map[string]int, error) {
	out := map[string]int{}
	if len(personaIDs) == 0 {
		return out, nil
	}
	args := make([]any, len(personaIDs))
	for i, id := range personaIDs {
		args[i] = id
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT persona_id, COUNT(*) FROM approvals WHERE state = 'pending' AND persona_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")+`) GROUP BY persona_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}
