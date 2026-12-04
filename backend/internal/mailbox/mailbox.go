package mailbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Kind string
type Trust string
type State string

const (
	KindQuestion Kind = "question"
	KindHandoff  Kind = "handoff"
	KindFinding  Kind = "finding"
	KindApproval Kind = "approval"
	KindResult   Kind = "result"

	TrustTrusted   Trust = "trusted"
	TrustUntrusted Trust = "untrusted"

	StateQueued      State = "queued"
	StateRunning     State = "running"
	StateHeld        State = "held"
	StateDone        State = "done"
	StateFailed      State = "failed"
	StateInterrupted State = "interrupted"
	StateCancelled   State = "cancelled"

	MaxHops   = 4
	HumanLane = "human"
)

func AgentLane(personaID string) string { return "agent:" + personaID }

// TrustOf: only a message that came straight from the user is trusted.
func TrustOf(origin string) Trust {
	if origin == "user" {
		return TrustTrusted
	}
	return TrustUntrusted
}

type Message struct {
	ID, ThreadID string
	Kind         Kind
	FromKind     string
	FromID       string
	Body         json.RawMessage
	IdemKey      string
	CreatedAt    time.Time
}

type Question struct {
	Text string `json:"text"`
}
type Handoff struct {
	Task       string `json:"task"`
	Context    string `json:"context"`
	Acceptance string `json:"acceptance"`
}
type Finding struct {
	Summary  string `json:"summary"`
	Severity string `json:"severity"`
}
type Approval struct {
	Action string `json:"action"`
	Server string `json:"server"`
	Tool   string `json:"tool"`
	Input  string `json:"input"`
	Reason string `json:"reason"`
}
type Result struct {
	Summary string `json:"summary"`
}

type Target struct{ Lane, ToID, Origin string }

type Delivery struct {
	ID, MessageID, ThreadID, Lane, ToID, Origin string
	Kind                                        Kind
	Trust                                       Trust
	Hop                                         int
	ParentID                                    string
	State                                       State
	Acted, Tainted                              bool
	TaintSources                                []string
	Attempt                                     int
	Error                                       string
	CreatedAt, UpdatedAt                        time.Time
}

var (
	ErrInvalidMessage = errors.New("mailbox: invalid message")
	ErrHopLimit       = errors.New("mailbox: hop limit reached")
	ErrBackToSender   = errors.New("mailbox: question or handoff back to the sender")
	ErrNotFound       = errors.New("mailbox: delivery not found")
	ErrBadState       = errors.New("mailbox: delivery is not in a state that allows this")
	ErrLaneBusy       = errors.New("mailbox: lane already has a running delivery")
)

type Store struct {
	DB    *sql.DB
	Now   func() time.Time
	NewID func() string
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Store) newID() string {
	if s.NewID != nil {
		return s.NewID()
	}
	return uuid.NewString()[:12]
}

func validBody(k Kind, body json.RawMessage) bool {
	var required []string
	var err error
	switch k {
	case KindQuestion:
		var v Question
		err = json.Unmarshal(body, &v)
		required = []string{v.Text}
	case KindHandoff:
		var v Handoff
		err = json.Unmarshal(body, &v)
		required = []string{v.Task, v.Acceptance}
	case KindFinding:
		var v Finding
		err = json.Unmarshal(body, &v)
		required = []string{v.Summary, v.Severity}
	case KindApproval:
		var v Approval
		err = json.Unmarshal(body, &v)
		required = []string{v.Action, v.Tool}
	case KindResult:
		var v Result
		err = json.Unmarshal(body, &v)
		required = []string{v.Summary}
	default:
		return false
	}
	if err != nil {
		return false
	}
	for _, r := range required {
		if strings.TrimSpace(r) == "" {
			return false
		}
	}
	return true
}

const deliverySelect = `SELECT d.id, d.message_id, d.thread_id, d.lane, d.to_id, d.origin, m.kind, d.trust, d.hop, d.parent_id, d.state, d.acted, d.tainted, d.taint_sources, d.attempt, d.error, d.created_at, d.updated_at
	FROM mailbox_deliveries d JOIN mailbox_messages m ON m.id = d.message_id WHERE `

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func queryDeliveries(ctx context.Context, q queryer, where string, args ...any) ([]Delivery, error) {
	rows, err := q.QueryContext(ctx, deliverySelect+where+` ORDER BY d.created_at, d.rowid`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Delivery{}
	for rows.Next() {
		var d Delivery
		var acted, tainted int
		var sources string
		var created, updated int64
		if err := rows.Scan(&d.ID, &d.MessageID, &d.ThreadID, &d.Lane, &d.ToID, &d.Origin, &d.Kind, &d.Trust, &d.Hop, &d.ParentID, &d.State, &acted, &tainted, &sources, &d.Attempt, &d.Error, &created, &updated); err != nil {
			return nil, err
		}
		d.Acted, d.Tainted = acted != 0, tainted != 0
		d.TaintSources = []string{}
		_ = json.Unmarshal([]byte(sources), &d.TaintSources)
		d.CreatedAt, d.UpdatedAt = time.Unix(created, 0), time.Unix(updated, 0)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) Enqueue(ctx context.Context, m Message, targets []Target, cause *Delivery) ([]Delivery, error) {
	if m.ThreadID == "" || len(targets) == 0 || !validBody(m.Kind, m.Body) {
		return nil, ErrInvalidMessage
	}
	hop := 1
	if cause != nil {
		hop = cause.Hop + 1
		if hop > MaxHops {
			return nil, ErrHopLimit
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if m.IdemKey != "" {
		var id string
		err := tx.QueryRowContext(ctx, `SELECT id FROM mailbox_messages WHERE thread_id = ? AND idem_key = ?`, m.ThreadID, m.IdemKey).Scan(&id)
		if err == nil {
			return queryDeliveries(ctx, tx, `d.message_id = ?`, id)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	if cause != nil && (m.Kind == KindQuestion || m.Kind == KindHandoff) {
		var fromKind, fromID string
		err := tx.QueryRowContext(ctx, `SELECT from_kind, from_id FROM mailbox_messages WHERE id = ?`, cause.MessageID).Scan(&fromKind, &fromID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		for _, t := range targets {
			if fromKind == "agent" && t.ToID != "" && t.ToID == fromID {
				return nil, ErrBackToSender
			}
		}
	}

	now := s.now().Unix()
	if m.ID == "" {
		m.ID = s.newID()
	}
	idem := any(nil)
	if m.IdemKey != "" {
		idem = m.IdemKey
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO mailbox_messages(id, thread_id, kind, from_kind, from_id, body, idem_key, created_at) VALUES(?,?,?,?,?,?,?,?)`,
		m.ID, m.ThreadID, string(m.Kind), m.FromKind, m.FromID, string(m.Body), idem, now); err != nil {
		return nil, err
	}
	for _, t := range targets {
		trust, parent := TrustOf(t.Origin), ""
		if cause != nil {
			parent = cause.ID
			if cause.Trust == TrustUntrusted {
				trust = TrustUntrusted
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO mailbox_deliveries(id, message_id, thread_id, lane, to_id, origin, trust, hop, parent_id, state, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			s.newID(), m.ID, m.ThreadID, t.Lane, t.ToID, t.Origin, string(trust), hop, parent, string(StateQueued), now, now); err != nil {
			return nil, err
		}
	}
	out, err := queryDeliveries(ctx, tx, `d.message_id = ?`, m.ID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// EnqueueRunning stores a user message and its delivery already running, in one transaction that fails with ErrLaneBusy and leaves nothing behind when the lane has a running or held delivery. A repeated idem key returns the earlier delivery as dup.
func (s *Store) EnqueueRunning(ctx context.Context, m Message, t Target) (d, dup *Delivery, err error) {
	if m.ThreadID == "" || !validBody(m.Kind, m.Body) {
		return nil, nil, ErrInvalidMessage
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	if m.IdemKey != "" {
		if ds, err := s.byIdem(ctx, tx, m.ThreadID, m.IdemKey); err != nil || ds != nil {
			return nil, ds, err
		}
	}
	if m.ID == "" {
		m.ID = s.newID()
	}
	idem := any(nil)
	if m.IdemKey != "" {
		idem = m.IdemKey
	}
	now, id := s.now().Unix(), s.newID()
	if _, err := tx.ExecContext(ctx, `INSERT INTO mailbox_messages(id, thread_id, kind, from_kind, from_id, body, idem_key, created_at) VALUES(?,?,?,?,?,?,?,?)`,
		m.ID, m.ThreadID, string(m.Kind), m.FromKind, m.FromID, string(m.Body), idem, now); err != nil {
		return nil, nil, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO mailbox_deliveries(id, message_id, thread_id, lane, to_id, origin, trust, hop, parent_id, state, created_at, updated_at)
		SELECT ?,?,?,?,?,?,?,1,'','running',?,? WHERE NOT EXISTS (SELECT 1 FROM mailbox_deliveries WHERE lane = ? AND state IN ('running', 'held'))`,
		id, m.ID, m.ThreadID, t.Lane, t.ToID, t.Origin, string(TrustOf(t.Origin)), now, now, t.Lane)
	if err != nil {
		return nil, nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, nil, ErrLaneBusy
	}
	ds, err := queryDeliveries(ctx, tx, `d.id = ?`, id)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return &ds[0], nil, nil
}

func (s *Store) byIdem(ctx context.Context, q interface {
	queryer
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, threadID, key string) (*Delivery, error) {
	var mid string
	err := q.QueryRowContext(ctx, `SELECT id FROM mailbox_messages WHERE thread_id = ? AND idem_key = ?`, threadID, key).Scan(&mid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ds, err := queryDeliveries(ctx, q, `d.message_id = ?`, mid)
	if err != nil || len(ds) == 0 {
		return nil, err
	}
	return &ds[0], nil
}

// ByIdem returns the delivery an earlier send with this key created, or nil.
func (s *Store) ByIdem(ctx context.Context, threadID, key string) (*Delivery, error) {
	return s.byIdem(ctx, s.DB, threadID, key)
}

// Claim is one guarded UPDATE, so concurrent callers cannot both win a lane. A held delivery still owns its lane, otherwise Resume would create a second running one.
func (s *Store) Claim(ctx context.Context, lane string) (*Delivery, error) {
	var id string
	err := s.DB.QueryRowContext(ctx, `UPDATE mailbox_deliveries SET state = 'running', updated_at = ?
		WHERE id = (SELECT id FROM mailbox_deliveries WHERE lane = ? AND state = 'queued' ORDER BY created_at, rowid LIMIT 1)
		AND NOT EXISTS (SELECT 1 FROM mailbox_deliveries WHERE lane = ? AND state IN ('running', 'held'))
		RETURNING id`, s.now().Unix(), lane, lane).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

func (s *Store) Get(ctx context.Context, id string) (*Delivery, error) {
	ds, err := queryDeliveries(ctx, s.DB, `d.id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(ds) == 0 {
		return nil, ErrNotFound
	}
	return &ds[0], nil
}

func (s *Store) MarkActed(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE mailbox_deliveries SET acted = 1, updated_at = ? WHERE id = ?`, s.now().Unix(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) Taint(ctx context.Context, id, source string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw string
	if err := tx.QueryRowContext(ctx, `SELECT taint_sources FROM mailbox_deliveries WHERE id = ?`, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	sources := []string{}
	_ = json.Unmarshal([]byte(raw), &sources)
	found := false
	for _, x := range sources {
		found = found || x == source
	}
	if !found && source != "" {
		sources = append(sources, source)
	}
	b, _ := json.Marshal(sources)
	if _, err := tx.ExecContext(ctx, `UPDATE mailbox_deliveries SET tainted = 1, taint_sources = ?, updated_at = ? WHERE id = ?`, string(b), s.now().Unix(), id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) transition(ctx context.Context, id string, to State, errText string, from ...State) error {
	ph := strings.TrimSuffix(strings.Repeat("?,", len(from)), ",")
	args := []any{string(to), errText, s.now().Unix(), id}
	for _, f := range from {
		args = append(args, string(f))
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE mailbox_deliveries SET state = ?, error = ?, updated_at = ? WHERE id = ? AND state IN (`+ph+`)`, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		return nil
	}
	if _, err := s.Get(ctx, id); err != nil {
		return err
	}
	return ErrBadState
}

func (s *Store) Hold(ctx context.Context, id string) error {
	return s.transition(ctx, id, StateHeld, "", StateRunning)
}

func (s *Store) Resume(ctx context.Context, id string) error {
	return s.transition(ctx, id, StateRunning, "", StateHeld)
}

func (s *Store) Complete(ctx context.Context, id string) error {
	return s.transition(ctx, id, StateDone, "", StateRunning, StateHeld)
}

func (s *Store) Fail(ctx context.Context, id, reason string) error {
	return s.transition(ctx, id, StateFailed, reason, StateRunning, StateHeld)
}

func (s *Store) Reconcile(ctx context.Context) (int, error) {
	n := 0
	for _, c := range []struct {
		acted int
		msg   string
	}{{0, "interrupted before acting; safe to retry"}, {1, "interrupted after acting; check before retrying"}} {
		res, err := s.DB.ExecContext(ctx, `UPDATE mailbox_deliveries SET state = 'interrupted', error = ?, updated_at = ? WHERE state IN ('running', 'held') AND acted = ?`, c.msg, s.now().Unix(), c.acted)
		if err != nil {
			return n, err
		}
		k, _ := res.RowsAffected()
		n += int(k)
	}
	return n, nil
}

func (s *Store) Thread(ctx context.Context, threadID string) ([]Delivery, error) {
	return queryDeliveries(ctx, s.DB, `d.thread_id = ?`, threadID)
}

// Cancel withdraws a delivery that was never claimed.
func (s *Store) Cancel(ctx context.Context, id string) error {
	return s.transition(ctx, id, StateCancelled, "", StateQueued)
}

func (s *Store) Message(ctx context.Context, id string) (*Message, error) {
	var m Message
	var body string
	var created int64
	err := s.DB.QueryRowContext(ctx, `SELECT id, thread_id, kind, from_kind, from_id, body, COALESCE(idem_key, ''), created_at FROM mailbox_messages WHERE id = ?`, id).
		Scan(&m.ID, &m.ThreadID, &m.Kind, &m.FromKind, &m.FromID, &body, &m.IdemKey, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m.Body, m.CreatedAt = json.RawMessage(body), time.Unix(created, 0)
	return &m, nil
}

// RunningTo reports which of the agents have a running delivery in any lane.
func (s *Store) RunningTo(ctx context.Context, toIDs []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(toIDs) == 0 {
		return out, nil
	}
	args := make([]any, len(toIDs))
	for i, l := range toIDs {
		args[i] = l
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT to_id FROM mailbox_deliveries WHERE state = 'running' AND to_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return nil, err
		}
		out[l] = true
	}
	return out, rows.Err()
}

// RunningLanes reports which of lanes have a running delivery.
func (s *Store) RunningLanes(ctx context.Context, lanes []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(lanes) == 0 {
		return out, nil
	}
	args := make([]any, len(lanes))
	for i, l := range lanes {
		args[i] = l
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT lane FROM mailbox_deliveries WHERE state = 'running' AND lane IN (`+strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return nil, err
		}
		out[l] = true
	}
	return out, rows.Err()
}
