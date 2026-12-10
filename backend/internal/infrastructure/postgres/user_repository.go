package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/lib/pq"

	"streampass/backend/internal/domain/user"
	apperrors "streampass/shared/errors"
)

// pqUniqueViolationCode is the Postgres SQLSTATE for a unique-constraint
// violation, used to translate a duplicate email insert into a
// domain-meaningful AppError.
const pqUniqueViolationCode = "23505"

const userSelectCols = `id, email, password_hash, created_at, updated_at, subscription_active_until,
	banned_at, trial_started_at, trial_ends_at, entitlement_source,
	COALESCE((
		SELECT period.plan_code
		FROM subscription_periods AS period
		WHERE period.user_id = users.id AND period.revoked_at IS NULL
			AND period.starts_at <= statement_timestamp() AND period.starts_at < users.subscription_active_until
		ORDER BY period.starts_at DESC, period.payment_id DESC
		LIMIT 1
	), users.plan_code, ''), subscription_canceled_at, referral_code`

// UserRepository implements user.Repository against the "users" table.
type UserRepository struct {
	db *sql.DB
}

// NewUserRepository builds a Postgres-backed user.Repository.
func NewUserRepository(db *sql.DB) *UserRepository {
	return &UserRepository{db: db}
}

// Create inserts a new user row (including optional trial entitlement).
func (r *UserRepository) Create(ctx context.Context, u *user.User) error {
	const q = `
		INSERT INTO users (
			id, email, password_hash, created_at, updated_at,
			subscription_active_until, trial_started_at, trial_ends_at, entitlement_source, referred_by
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING referral_code`

	for range 5 {
		err := r.db.QueryRowContext(ctx, q,
			u.ID, u.Email, u.PasswordHash, u.CreatedAt, u.UpdatedAt,
			nullTime(u.SubscriptionActiveUntil), nullTime(u.TrialStartedAt),
			nullTime(u.TrialEndsAt), nullString(u.EntitlementSource), u.ReferredBy,
		).Scan(&u.ReferralCode)
		if err == nil {
			return nil
		}
		if referralCodeCollision(err) {
			continue
		}
		if isUniqueViolation(err) {
			return apperrors.New(apperrors.CodeAlreadyExists, "email already registered")
		}
		return apperrors.Wrap(apperrors.CodeInternal, "failed to insert user", err)
	}
	return apperrors.New(apperrors.CodeUnavailable, "could not allocate a unique referral code")
}

func nullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// FindByEmail looks up a user by email.
func (r *UserRepository) FindByEmail(ctx context.Context, email string) (*user.User, error) {
	q := `SELECT ` + userSelectCols + ` FROM users WHERE lower(btrim(email)) = lower(btrim($1))`
	return r.scanOne(r.db.QueryRowContext(ctx, q, email), email)
}

func (r *UserRepository) FindByReferralCode(ctx context.Context, code string) (*user.User, error) {
	const q = `SELECT ` + userSelectCols + ` FROM users WHERE referral_code = $1 AND banned_at IS NULL`
	return r.scanOne(r.db.QueryRowContext(ctx, q, code), "")
}

func (r *UserRepository) RotateReferralCode(ctx context.Context, id user.ID) (string, error) {
	for range 5 {
		var code string
		err := r.db.QueryRowContext(ctx, `
			WITH updated_code AS (SELECT new_referral_code() AS code)
			UPDATE users SET referral_code = updated_code.code
			FROM updated_code WHERE id = $1 AND referral_code <> updated_code.code
			RETURNING referral_code`, id).Scan(&code)
		if err == nil {
			return code, nil
		}
		if referralCodeCollision(err) || errors.Is(err, sql.ErrNoRows) {
			continue
		}
		return "", apperrors.Wrap(apperrors.CodeInternal, "failed to renew referral code", err)
	}
	return "", apperrors.New(apperrors.CodeUnavailable, "could not allocate a new referral code")
}

func referralCodeCollision(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == pqUniqueViolationCode && pqErr.Constraint == "users_referral_code_key"
}

// FindByID looks up a user by ID.
func (r *UserRepository) FindByID(ctx context.Context, id user.ID) (*user.User, error) {
	q := `SELECT ` + userSelectCols + ` FROM users WHERE id = $1`
	return r.scanOne(r.db.QueryRowContext(ctx, q, id), string(id))
}

func (r *UserRepository) scanOne(row *sql.Row, lookupKey string) (*user.User, error) {
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, user.ErrNotFound(lookupKey)
	}
	if err != nil {
		return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to scan user row", err)
	}
	return u, nil
}

func scanUser(scanner interface {
	Scan(dest ...any) error
}) (*user.User, error) {
	var u user.User
	var subUntil, bannedAt, trialStart, trialEnd, canceledAt sql.NullTime
	var entitlement sql.NullString
	err := scanner.Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.CreatedAt, &u.UpdatedAt,
		&subUntil, &bannedAt, &trialStart, &trialEnd, &entitlement, &u.PlanCode, &canceledAt, &u.ReferralCode,
	)
	if err != nil {
		return nil, err
	}
	if subUntil.Valid {
		u.SubscriptionActiveUntil = &subUntil.Time
	}
	if bannedAt.Valid {
		u.BannedAt = &bannedAt.Time
	}
	if trialStart.Valid {
		u.TrialStartedAt = &trialStart.Time
	}
	if trialEnd.Valid {
		u.TrialEndsAt = &trialEnd.Time
	}
	if entitlement.Valid {
		u.EntitlementSource = entitlement.String
	}
	if canceledAt.Valid {
		u.SubscriptionCanceledAt = &canceledAt.Time
	}
	return &u, nil
}

// isUniqueViolation detects Postgres unique-constraint violations via the
// driver's typed error rather than string matching.
func isUniqueViolation(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && string(pqErr.Code) == pqUniqueViolationCode
}

// ExtendSubscription sets the user's subscription expiry timestamp.
func (r *UserRepository) ExtendSubscription(ctx context.Context, id user.ID, activeUntil time.Time) error {
	const q = `
		UPDATE users
		SET subscription_active_until = $2,
		    entitlement_source = CASE
		      WHEN entitlement_source IS NULL OR entitlement_source = 'trial' THEN 'paid'
		      ELSE entitlement_source
		    END,
		    subscription_canceled_at = NULL,
		    updated_at = NOW()
		WHERE id = $1`
	res, err := r.db.ExecContext(ctx, q, id, activeUntil)
	if err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to extend subscription", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to confirm subscription update", err)
	}
	if n == 0 {
		return user.ErrNotFound(string(id))
	}
	return nil
}

// ActivatePaidPlan extends access after webhook confirmation and stores plan_code.
func (r *UserRepository) ActivatePaidPlan(ctx context.Context, id user.ID, activeUntil time.Time, planCode string) error {
	const q = `
		UPDATE users
		SET subscription_active_until = $2,
		    entitlement_source = 'paid',
		    plan_code = NULLIF($3, ''),
		    subscription_canceled_at = NULL,
		    updated_at = NOW()
		WHERE id = $1`
	res, err := r.db.ExecContext(ctx, q, id, activeUntil, planCode)
	if err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to activate paid plan", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to confirm paid plan update", err)
	}
	if n == 0 {
		return user.ErrNotFound(string(id))
	}
	return nil
}

// CancelAutoRenew records cancel intent; access remains until subscription_active_until.
func (r *UserRepository) CancelAutoRenew(ctx context.Context, id user.ID, now time.Time) error {
	const q = `
		UPDATE users
		SET subscription_canceled_at = COALESCE(subscription_canceled_at, $2),
		    updated_at = $2
		WHERE id = $1`
	res, err := r.db.ExecContext(ctx, q, id, now)
	if err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to cancel subscription", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to confirm subscription cancel", err)
	}
	if n == 0 {
		return user.ErrNotFound(string(id))
	}
	return nil
}

// ClearSubscription removes Premium access.
func (r *UserRepository) ClearSubscription(ctx context.Context, id user.ID, now time.Time) error {
	const q = `
		WITH cleared AS (
			UPDATE users SET subscription_active_until = NULL, updated_at = $2 WHERE id = $1 RETURNING id
		), revoked AS (
			UPDATE subscription_periods SET revoked_at = $2
			WHERE user_id IN (SELECT id FROM cleared) AND revoked_at IS NULL
		)
		SELECT count(*) FROM cleared`
	var n int
	if err := r.db.QueryRowContext(ctx, q, id, now).Scan(&n); err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to clear subscription", err)
	}
	if n == 0 {
		return user.ErrNotFound(string(id))
	}
	return nil
}

// SetBanned sets or clears banned_at (nil = unban).
func (r *UserRepository) SetBanned(ctx context.Context, id user.ID, bannedAt *time.Time, now time.Time) error {
	const q = `UPDATE users SET banned_at = $2, updated_at = $3 WHERE id = $1`
	res, err := r.db.ExecContext(ctx, q, id, bannedAt, now)
	if err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to update ban status", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to confirm ban update", err)
	}
	if n == 0 {
		return user.ErrNotFound(string(id))
	}
	return nil
}

// UpdatePasswordHash replaces the password hash and bumps updated_at.
func (r *UserRepository) UpdatePasswordHash(ctx context.Context, id user.ID, passwordHash string, now time.Time) error {
	const q = `UPDATE users SET password_hash = $2, updated_at = $3 WHERE id = $1`
	res, err := r.db.ExecContext(ctx, q, id, passwordHash, now)
	if err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to update password", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to confirm password update", err)
	}
	if n == 0 {
		return user.ErrNotFound(string(id))
	}
	return nil
}

// Delete removes the user and cascading payment rows in one transaction.
func (r *UserRepository) Delete(ctx context.Context, id user.ID) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to begin delete user tx", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM payments WHERE user_id = $1`, id); err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to delete user payments", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM orders WHERE user_id = $1`, id); err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to delete user orders", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_devices WHERE user_id = $1`, id); err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to delete user devices", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = $1`, id)
	if err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to delete user", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to confirm user delete", err)
	}
	if n == 0 {
		return user.ErrNotFound(string(id))
	}
	if err := tx.Commit(); err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to commit delete user", err)
	}
	return nil
}

// List returns every registered user, newest first.
func (r *UserRepository) List(ctx context.Context) ([]*user.User, error) {
	return r.SearchByEmail(ctx, "")
}

// SearchByEmail returns users matching email substring (ILIKE), or all when q empty.
func (r *UserRepository) SearchByEmail(ctx context.Context, q string) ([]*user.User, error) {
	q = strings.TrimSpace(q)
	var rows *sql.Rows
	var err error
	if q == "" {
		rows, err = r.db.QueryContext(ctx, `SELECT `+userSelectCols+` FROM users ORDER BY created_at DESC`)
	} else {
		rows, err = r.db.QueryContext(ctx,
			`SELECT `+userSelectCols+` FROM users WHERE email ILIKE '%' || $1 || '%' ORDER BY created_at DESC`, q)
	}
	if err != nil {
		return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to list users", err)
	}
	defer rows.Close()

	var users []*user.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to scan user row", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, apperrors.Wrap(apperrors.CodeInternal, "failed while iterating users", err)
	}
	if users == nil {
		users = []*user.User{}
	}
	return users, nil
}
