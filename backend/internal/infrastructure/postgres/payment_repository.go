package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"streampass/backend/internal/domain/subscription"
	apperrors "streampass/shared/errors"
)

// PaymentRepository implements subscription.PaymentRepository against the
// "payments" table.
type PaymentRepository struct {
	db *sql.DB
}

// NewPaymentRepository builds a Postgres-backed subscription.PaymentRepository.
func NewPaymentRepository(db *sql.DB) *PaymentRepository {
	return &PaymentRepository{db: db}
}

const paymentSelectCols = `
	id, COALESCE(user_id, ''), provider_id, amount_rub, period_days, status, created_at,
	COALESCE(provider, 'yookassa'), COALESCE(currency, 'RUB'),
	telegram_user_id, COALESCE(tariff, ''), COALESCE(tx_hash, ''), paid_at,
	COALESCE(order_id, '')`

func scanPayment(scanner interface {
	Scan(dest ...any) error
}) (*subscription.Payment, error) {
	var p subscription.Payment
	var tgID sql.NullInt64
	var paidAt sql.NullTime
	err := scanner.Scan(
		&p.ID, &p.UserID, &p.ProviderID, &p.AmountRUB, &p.PeriodDays, &p.Status, &p.CreatedAt,
		&p.Provider, &p.Currency, &tgID, &p.Tariff, &p.TxHash, &paidAt, &p.OrderID,
	)
	if err != nil {
		return nil, err
	}
	if tgID.Valid {
		v := tgID.Int64
		p.TelegramUserID = &v
	}
	if paidAt.Valid {
		t := paidAt.Time
		p.PaidAt = &t
	}
	return &p, nil
}

// Create inserts a new pending payment row.
func (r *PaymentRepository) Create(ctx context.Context, p *subscription.Payment) error {
	if p.Provider == "" {
		p.Provider = "yookassa"
	}
	if p.Currency == "" {
		p.Currency = "RUB"
	}
	const q = `
		INSERT INTO payments (
			id, user_id, provider_id, amount_rub, period_days, status, created_at,
			provider, currency, telegram_user_id, tariff, tx_hash, paid_at, order_id
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`

	var tg any
	if p.TelegramUserID != nil {
		tg = *p.TelegramUserID
	}
	var orderID any
	if p.OrderID != "" {
		orderID = p.OrderID
	}
	_, err := r.db.ExecContext(ctx, q,
		p.ID, p.UserID, p.ProviderID, p.AmountRUB, p.PeriodDays, p.Status, p.CreatedAt,
		p.Provider, p.Currency, tg, p.Tariff, nullIfEmpty(p.TxHash), p.PaidAt, orderID,
	)
	if err != nil {
		return apperrors.Wrap(apperrors.CodeInternal, "failed to insert payment", err)
	}
	return nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// FindByProviderID looks up a payment by the payment provider's own ID —
// used to make webhook processing idempotent against redelivery.
func (r *PaymentRepository) FindByProviderID(ctx context.Context, providerID string) (*subscription.Payment, error) {
	q := `SELECT ` + paymentSelectCols + ` FROM payments WHERE provider_id = $1`
	p, err := scanPayment(r.db.QueryRowContext(ctx, q, providerID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperrors.New(apperrors.CodeNotFound, "payment not found").
			WithDetails(map[string]any{"provider_id": providerID})
	}
	if err != nil {
		return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to scan payment row", err)
	}
	return p, nil
}

// FindByID looks up a payment by our primary key (Telegram invoice payload).
func (r *PaymentRepository) FindByID(ctx context.Context, id string) (*subscription.Payment, error) {
	q := `SELECT ` + paymentSelectCols + ` FROM payments WHERE id = $1`
	p, err := scanPayment(r.db.QueryRowContext(ctx, q, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperrors.New(apperrors.CodeNotFound, "payment not found").
			WithDetails(map[string]any{"id": id})
	}
	if err != nil {
		return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to scan payment row", err)
	}
	return p, nil
}

// FindByTxHash looks up a payment by blockchain tx hash (USDT idempotency).
func (r *PaymentRepository) FindByTxHash(ctx context.Context, txHash string) (*subscription.Payment, error) {
	q := `SELECT ` + paymentSelectCols + ` FROM payments WHERE tx_hash = $1`
	p, err := scanPayment(r.db.QueryRowContext(ctx, q, txHash))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperrors.New(apperrors.CodeNotFound, "payment not found").
			WithDetails(map[string]any{"tx_hash": txHash})
	}
	if err != nil {
		return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to scan payment row", err)
	}
	return p, nil
}

// Credit serializes payment delivery and extends access using the latest expiry.
func (r *PaymentRepository) Credit(ctx context.Context, id, chargeID string, tgUserID *int64, now time.Time) (time.Time, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return time.Time{}, false, apperrors.Wrap(apperrors.CodeInternal, "failed to start payment settlement", err)
	}
	defer tx.Rollback()

	until, credited, err := creditPayment(ctx, tx, id, chargeID, tgUserID, now)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return time.Time{}, false, apperrors.Wrap(apperrors.CodeInternal, "failed to settle payment", err)
	}
	return until, credited, nil
}

func creditPayment(ctx context.Context, tx *sql.Tx, id, chargeID string, tgUserID *int64, now time.Time) (time.Time, bool, error) {
	payment, err := scanPayment(tx.QueryRowContext(ctx, `SELECT `+paymentSelectCols+` FROM payments WHERE id = $1 FOR UPDATE`, id))
	if err != nil {
		return time.Time{}, false, err
	}
	if payment.UserID == "" {
		if payment.Status != subscription.PaymentPending {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, settlePayment(ctx, tx, payment, chargeID, nil, now)
	}
	var expiry sql.NullTime
	var inviter sql.NullString
	var referralRewardedAt sql.NullTime
	var existingSource, existingPlan string
	if err := tx.QueryRowContext(ctx, `SELECT subscription_active_until, referred_by, referral_rewarded_at,
		COALESCE(entitlement_source, ''), COALESCE(plan_code, '')
		FROM users WHERE id = $1 FOR UPDATE`, payment.UserID).
		Scan(&expiry, &inviter, &referralRewardedAt, &existingSource, &existingPlan); err != nil {
		return time.Time{}, false, err
	}
	if payment.Status != subscription.PaymentPending {
		return expiry.Time, false, nil
	}
	base := now
	if expiry.Valid && expiry.Time.After(base) {
		base = expiry.Time
	}
	until := base.Add(time.Duration(payment.PeriodDays) * 24 * time.Hour)
	plan := subscription.NormalizePlanCode(payment.Tariff)
	if plan == "" {
		plan = subscription.PlanPersonalBasic
	}
	startsAt := now
	immediate := true
	if base.After(now) && (existingSource == "paid" || existingSource == "admin" ||
		(existingSource == "" && existingPlan != "")) {
		startsAt = base
		immediate = false
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO subscription_periods (payment_id, user_id, starts_at, ends_at, plan_code)
		VALUES ($1, $2, $3, $4, $5)`, payment.ID, payment.UserID, startsAt, until, plan); err != nil {
		return time.Time{}, false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET subscription_active_until = $2,
		entitlement_source = 'paid', plan_code = CASE WHEN $5 THEN $3 ELSE plan_code END,
		subscription_canceled_at = NULL, updated_at = $4 WHERE id = $1`,
		payment.UserID, until, plan, now, immediate); err != nil {
		return time.Time{}, false, err
	}
	if err := settlePayment(ctx, tx, payment, chargeID, tgUserID, now); err != nil {
		return time.Time{}, false, err
	}
	if inviter.Valid && !referralRewardedAt.Valid && payment.PeriodDays >= 30 && payment.AmountRUB > 0 {
		if err := creditReferralBonus(ctx, tx, payment.UserID, inviter.String, tgUserID, now); err != nil {
			return time.Time{}, false, err
		}
	}
	return until, true, nil
}

func settlePayment(ctx context.Context, tx *sql.Tx, payment *subscription.Payment, chargeID string, tgUserID *int64, now time.Time) error {
	if payment.OrderID != "" {
		result, err := tx.ExecContext(ctx, `UPDATE orders SET status = $2, paid_at = COALESCE(paid_at, $5)
			WHERE id = $1 AND user_id IS NOT DISTINCT FROM NULLIF($3, '') AND status IN ($4, $2)`,
			payment.OrderID, subscription.OrderPaid, payment.UserID, subscription.OrderPending, now)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return errors.New("payment order unavailable")
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE payments SET status = $2, paid_at = COALESCE(paid_at, $3),
		tx_hash = COALESCE(NULLIF($4, ''), tx_hash),
		telegram_user_id = COALESCE($5, telegram_user_id) WHERE id = $1`,
		payment.ID, subscription.PaymentSucceeded, now, chargeID, tgUserID)
	return err
}

// creditReferralBonus shares the payment transaction and serializes awards
// for the inviter, including when several referrals pay concurrently.
func creditReferralBonus(ctx context.Context, tx *sql.Tx, buyerID, inviterID string, tgUserID *int64, now time.Time) error {
	var banned bool
	err := tx.QueryRowContext(ctx, `SELECT banned_at IS NOT NULL FROM users WHERE id = $1 FOR UPDATE`, inviterID).Scan(&banned)
	if errors.Is(err, sql.ErrNoRows) || banned {
		return nil
	}
	if err != nil {
		return err
	}
	var sameIdentity bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM user_devices AS buyer
			JOIN user_devices AS inviter USING (device_id)
			WHERE buyer.user_id = $1 AND inviter.user_id = $2
		) OR EXISTS (
			SELECT 1 FROM payments
			WHERE user_id = $2 AND telegram_user_id = $3::bigint AND status = $4
		)`, buyerID, inviterID, tgUserID, subscription.PaymentSucceeded).Scan(&sameIdentity); err != nil || sameIdentity {
		return err
	}

	var awardCount int
	err = tx.QueryRowContext(ctx, `
		INSERT INTO referral_bonus_monthly (inviter_id, month_start, awarded)
		VALUES ($1, date_trunc('month', $2::timestamptz AT TIME ZONE 'UTC')::date, 1)
		ON CONFLICT (inviter_id, month_start) DO UPDATE SET awarded = referral_bonus_monthly.awarded + 1
		WHERE referral_bonus_monthly.awarded < 5
		RETURNING awarded`, inviterID, now).Scan(&awardCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET referral_rewarded_at = $2 WHERE id = $1`, buyerID, now); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE users
		SET subscription_active_until = GREATEST(subscription_active_until, $2::timestamptz) + INTERVAL '72 hours',
		    entitlement_source = CASE WHEN COALESCE(entitlement_source, '') IN ('', 'trial') THEN 'referral'
		                              ELSE entitlement_source END,
		    updated_at = $2
		WHERE id = $1`, inviterID, now)
	return err
}

// CancelPending records the provider's terminal failure and releases the open order.
func (r *PaymentRepository) CancelPending(ctx context.Context, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var orderID sql.NullString
	err = tx.QueryRowContext(ctx, `UPDATE payments SET status = $2
		WHERE id = $1 AND status = $3 RETURNING order_id`,
		id, subscription.PaymentFailed, subscription.PaymentPending).Scan(&orderID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if orderID.Valid {
		_, err = tx.ExecContext(ctx, `UPDATE orders SET status = $2
			WHERE id = $1 AND status = $3 AND resumable`,
			orderID.String, subscription.OrderCanceled, subscription.OrderPending)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *PaymentRepository) Refund(ctx context.Context, id string, now time.Time) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	payment, err := scanPayment(tx.QueryRowContext(ctx, `SELECT `+paymentSelectCols+` FROM payments WHERE id = $1 FOR UPDATE`, id))
	if err != nil {
		return false, err
	}
	if payment.Status != subscription.PaymentSucceeded && payment.Status != subscription.PaymentPending {
		return true, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE payments SET status = $2 WHERE id = $1`, id, subscription.PaymentRefunded); err != nil {
		return false, err
	}
	if payment.Status == subscription.PaymentPending {
		if payment.OrderID != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE orders SET status = $2 WHERE id = $1 AND status = $3`,
				payment.OrderID, subscription.OrderCanceled, subscription.OrderPending); err != nil {
				return false, err
			}
		}
		return true, tx.Commit()
	}
	if payment.UserID == "" {
		return true, tx.Commit()
	}
	userID := payment.UserID
	var expiry sql.NullTime
	if err := tx.QueryRowContext(ctx, `SELECT subscription_active_until FROM users WHERE id = $1 FOR UPDATE`, userID).
		Scan(&expiry); err != nil {
		return false, err
	}
	var starts, ends time.Time
	var wasRevoked sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT starts_at, ends_at, revoked_at FROM subscription_periods WHERE payment_id = $1`, id).
		Scan(&starts, &ends, &wasRevoked)
	if errors.Is(err, sql.ErrNoRows) {
		return false, tx.Commit()
	}
	if err != nil {
		return false, err
	}
	if !wasRevoked.Valid {
		if _, err := tx.ExecContext(ctx, `UPDATE subscription_periods SET revoked_at = $2 WHERE payment_id = $1`, id, now); err != nil {
			return false, err
		}
		if expiry.Valid && expiry.Time.After(now) {
			purchasedFrom := ends.Add(-time.Duration(payment.PeriodDays) * 24 * time.Hour)
			from := laterTime(starts, purchasedFrom)
			from = laterTime(from, now)
			remaining := ends.Sub(from)
			if remaining > 0 {
				// Shift later purchases by the remaining time removed from this one.
				if _, err := tx.ExecContext(ctx, `UPDATE subscription_periods
					SET starts_at = starts_at - $3 * interval '1 microsecond',
					    ends_at = ends_at - $3 * interval '1 microsecond'
					WHERE user_id = $1 AND starts_at >= $2 AND revoked_at IS NULL`, userID, ends, remaining.Microseconds()); err != nil {
					return false, err
				}
				until := laterTime(expiry.Time.Add(-remaining), now)
				if _, err := tx.ExecContext(ctx, `UPDATE users SET subscription_active_until = $2, updated_at = $3,
					entitlement_source = CASE WHEN trial_ends_at > $3 AND $2 <= trial_ends_at THEN 'trial' ELSE entitlement_source END,
					plan_code = CASE WHEN $4 THEN NULL ELSE plan_code END WHERE id = $1`,
					userID, until, now, !starts.After(now)); err != nil {
					return false, err
				}
			}
		}
	}
	return true, tx.Commit()
}

func laterTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// ListByUserID returns payments for a user, newest first.
func (r *PaymentRepository) ListByUserID(ctx context.Context, userID string) ([]*subscription.Payment, error) {
	q := `SELECT ` + paymentSelectCols + ` FROM payments WHERE user_id = $1 ORDER BY created_at DESC`

	rows, err := r.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to list payments", err)
	}
	defer rows.Close()

	var out []*subscription.Payment
	for rows.Next() {
		p, err := scanPayment(rows)
		if err != nil {
			return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to scan payment row", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, apperrors.Wrap(apperrors.CodeInternal, "failed while iterating payments", err)
	}
	if out == nil {
		out = []*subscription.Payment{}
	}
	return out, nil
}

// PurchaseFunnel counts recent registrations, checkout starters and payers once per account.
func (r *PaymentRepository) PurchaseFunnel(ctx context.Context) ([3]int64, error) {
	var counts [3]int64
	err := r.db.QueryRowContext(ctx, `SELECT count(*),
		count(*) FILTER (WHERE EXISTS (SELECT 1 FROM orders WHERE user_id = users.id)),
		count(*) FILTER (WHERE EXISTS (SELECT 1 FROM payments WHERE user_id = users.id AND paid_at IS NOT NULL))
		FROM users WHERE created_at >= now() - interval '30 days'`).Scan(&counts[0], &counts[1], &counts[2])
	return counts, err
}
