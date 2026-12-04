package hub

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

var ErrUnknownSession = errors.New("hub: unknown or expired token")

// Session is what a hub token unlocks.
type Session struct{ UserID, PersonaID, ChatID string }

type Sessions struct {
	DB  *sql.DB
	Now func() time.Time
}

func (x *Sessions) now() time.Time {
	if x.Now != nil {
		return x.Now()
	}
	return time.Now()
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Issue returns a new token; only its SHA-256 is stored.
func (x *Sessions) Issue(ctx context.Context, s Session, ttl time.Duration) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)
	now := x.now()
	_, _ = x.DB.ExecContext(ctx, `DELETE FROM hub_sessions WHERE expires_at <= ?`, now.UnixMilli())
	_, err := x.DB.ExecContext(ctx, `INSERT INTO hub_sessions(token, user_id, persona_id, chat_id, created_at, expires_at) VALUES(?,?,?,?,?,?)`,
		hashToken(token), s.UserID, s.PersonaID, s.ChatID, now.UnixMilli(), now.Add(ttl).UnixMilli())
	return token, err
}

func (x *Sessions) Resolve(ctx context.Context, token string) (Session, error) {
	var s Session
	var exp int64
	err := x.DB.QueryRowContext(ctx, `SELECT user_id, persona_id, chat_id, expires_at FROM hub_sessions WHERE token = ?`, hashToken(token)).
		Scan(&s.UserID, &s.PersonaID, &s.ChatID, &exp)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && exp <= x.now().UnixMilli()) {
		return Session{}, ErrUnknownSession
	}
	return s, err
}

func (x *Sessions) Revoke(ctx context.Context, token string) error {
	_, err := x.DB.ExecContext(ctx, `DELETE FROM hub_sessions WHERE token = ?`, hashToken(token))
	return err
}
