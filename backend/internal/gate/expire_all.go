package gate

import "context"

// ExpireAllPending ends every pending approval; after a restart nothing is waiting for an answer.
func (a *Approvals) ExpireAllPending(ctx context.Context) (int, error) {
	res, err := a.DB.ExecContext(ctx, `UPDATE approvals SET state = 'expired', decided_at = ? WHERE state = 'pending'`, a.now().Unix())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}
