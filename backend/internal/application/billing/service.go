package billing

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"streampass/backend/internal/domain/subscription"
	"streampass/backend/internal/domain/user"
	apperrors "streampass/shared/errors"
	"streampass/shared/idgen"
	"streampass/shared/logger"
)

// Plan describes a sellable subscription plan. Loaded from config
// (BILLING-001: prices never hard-coded in clients).
type Plan struct {
	Code        string // personal_basic | personal_pro | business (aliases normalized on resolve)
	Title       string
	AmountRUB   int64 // RUB for card providers; Stars for Telegram mode
	PeriodDays  int
	Currency    string // RUB | XTR
	MaxDevices  int
	MaxUsers    int
	Description string
}

// TelegramInvoicer creates Stars invoice links keyed by our payment id.
type TelegramInvoicer interface {
	CreateInvoiceForPayment(ctx context.Context, paymentID, title string, stars int) (string, error)
	MarkSucceededCharge(providerPaymentID string)
}

// Service implements the Billing use cases.
type Service struct {
	webhookProviders     map[string]PaymentProvider
	cardCheckoutDisabled bool
	users                user.Repository
	payments             subscription.PaymentRepository
	orders               subscription.OrderRepository
	provider             PaymentProvider
	telegram             TelegramInvoicer
	plans                []Plan
	clock                Clock
	log                  *logger.Logger
}

// NewService wires the Billing service via constructor injection.
func NewService(
	users user.Repository,
	payments subscription.PaymentRepository,
	orders subscription.OrderRepository,
	provider PaymentProvider,
	plans []Plan,
	clock Clock,
	log *logger.Logger,
) *Service {
	if len(plans) == 0 {
		plans = []Plan{{
			Code: subscription.PlanPersonalBasic, Title: "Personal Basic",
			AmountRUB: 299, PeriodDays: 30, Currency: "RUB",
			MaxDevices: subscription.MaxDevicesForPlan(subscription.PlanPersonalBasic), MaxUsers: 1,
		}}
	}
	for i := range plans {
		if plans[i].Currency == "" {
			plans[i].Currency = "RUB"
		}
	}
	return &Service{
		users: users, payments: payments, orders: orders,
		provider: provider, plans: plans, clock: clock, log: log.With("billing_service"),
	}
}

// SetTelegramInvoicer enables Stars invoice creation for POST /payments.
func (s *Service) SetWebhookProvider(name string, provider PaymentProvider) {
	if s.webhookProviders == nil {
		s.webhookProviders = make(map[string]PaymentProvider)
	}
	s.webhookProviders[name] = provider
}

func (s *Service) SetCardCheckoutEnabled(enabled bool) { s.cardCheckoutDisabled = !enabled }

func (s *Service) SetTelegramInvoicer(inv TelegramInvoicer) { s.telegram = inv }

// ListPlans returns available tariffs for GET /plans.
// Prefer BILLING-001 canonical codes when present; otherwise return full catalog
// (Telegram Stars month/quarter/year).
func (s *Service) ListPlans() []Plan {
	out := make([]Plan, 0, len(subscription.CanonicalPlanCodes))
	for _, code := range subscription.CanonicalPlanCodes {
		for _, p := range s.plans {
			if p.Code == code {
				out = append(out, p)
				break
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	// Telegram Stars / period SKUs when canonical MVP plans are not configured.
	seen := map[string]bool{}
	out = make([]Plan, 0, len(s.plans))
	for _, p := range s.plans {
		if seen[p.Code] {
			continue
		}
		seen[p.Code] = true
		out = append(out, p)
	}
	return out
}

func (s *Service) resolvePlan(code string) (Plan, error) {
	code = subscription.NormalizePlanCode(code)
	for _, p := range s.plans {
		if p.Code == code {
			return p, nil
		}
	}
	// Legacy alias rows still in catalog (basic/pro/month) → map to canonical plan fields.
	for _, p := range s.plans {
		if subscription.NormalizePlanCode(p.Code) == code {
			p.Code = code
			return p, nil
		}
	}
	return Plan{}, apperrors.New(apperrors.CodeInvalidInput, "unknown plan").
		WithDetails(map[string]any{"field": "plan_code", "plan_code": code})
}

// CreateOrder creates a PENDING order for a plan (BILLING-001 step).
func (s *Service) CreateOrder(ctx context.Context, userID user.ID, planCode string) (*subscription.Order, error) {
	return s.createOrder(ctx, userID, planCode, false)
}

func (s *Service) ResumeCheckoutOrder(ctx context.Context, userID user.ID, planCode string) (*subscription.Order, error) {
	return s.createOrder(ctx, userID, planCode, true)
}

func (s *Service) createOrder(ctx context.Context, userID user.ID, planCode string, resume bool) (*subscription.Order, error) {
	if _, err := s.users.FindByID(ctx, userID); err != nil {
		return nil, err
	}
	plan, err := s.resolvePlan(planCode)
	if err != nil {
		return nil, err
	}
	order := &subscription.Order{
		ID:         idgen.New(),
		UserID:     string(userID),
		PlanCode:   plan.Code,
		AmountRUB:  plan.AmountRUB,
		PeriodDays: plan.PeriodDays,
		Currency:   plan.Currency,
		Status:     subscription.OrderPending,
		CreatedAt:  s.clock.Now(),
	}
	if s.orders == nil {
		return nil, apperrors.New(apperrors.CodeInternal, "orders repository not configured")
	}
	save := s.orders.Create
	if resume {
		save = s.orders.ResumeOrCreate
	}
	if err := save(ctx, order); err != nil {
		s.log.Error(ctx, err)
		return nil, apperrors.Wrap(apperrors.CodeInternal, "failed to create order", err)
	}
	return order, nil
}

// CreatePayment starts a new payment for the user's subscription.
// Flow: Order (existing or new) → Payment → Provider URL. Never activates access.
func (s *Service) CreatePayment(ctx context.Context, userID user.ID, planCode string) (confirmationURL string, err error) {
	return s.CreatePaymentForOrder(ctx, userID, planCode, "")
}

// CreatePaymentForOrder creates a provider payment for planCode and/or existing orderID.
func (s *Service) CreatePaymentForOrder(ctx context.Context, userID user.ID, planCode, orderID string) (confirmationURL string, err error) {
	if s.cardCheckoutDisabled && s.telegram == nil {
		return "", apperrors.New(apperrors.CodePaymentFailed, "checkout is not configured")
	}
	if _, err := s.users.FindByID(ctx, userID); err != nil {
		return "", err
	}

	var plan Plan
	if orderID != "" {
		if s.orders == nil {
			return "", apperrors.New(apperrors.CodeInternal, "orders repository not configured")
		}
		order, err := s.orders.FindByID(ctx, orderID)
		if err != nil {
			return "", err
		}
		if order.UserID != string(userID) {
			return "", apperrors.New(apperrors.CodeForbidden, "order does not belong to user")
		}
		if order.Status != subscription.OrderPending {
			return "", apperrors.New(apperrors.CodeInvalidInput, "order is not pending").
				WithDetails(map[string]any{"status": string(order.Status)})
		}
		plan, err = s.resolvePlan(order.PlanCode)
		if err != nil {
			return "", err
		}
		// Prefer amounts locked on the order row.
		plan.AmountRUB = order.AmountRUB
		plan.PeriodDays = order.PeriodDays
		if order.Currency != "" {
			plan.Currency = order.Currency
		}
	} else {
		var err error
		plan, err = s.resolvePlan(planCode)
		if err != nil {
			return "", err
		}
		if s.orders != nil {
			order, err := s.CreateOrder(ctx, userID, plan.Code)
			if err != nil {
				return "", err
			}
			orderID = order.ID
		}
	}

	if s.telegram != nil && (plan.Currency != "XTR" || plan.AmountRUB <= 0 || int64(int(plan.AmountRUB)) != plan.AmountRUB) {
		return "", apperrors.New(apperrors.CodeInvalidInput, "order is not payable in Telegram Stars")
	}
	if orderID == "" {
		return s.startCheckout(ctx, userID, plan, orderID)
	}
	url, claimed, err := s.orders.ClaimCheckout(ctx, orderID)
	if err != nil {
		return "", err
	}
	if url != "" {
		return url, nil
	}
	if !claimed {
		return "", apperrors.New(apperrors.CodeConflict, "checkout already started; check payment status")
	}
	url, err = s.startCheckout(ctx, userID, plan, orderID)
	if err != nil {
		// Telegram links are only shared after SaveCheckoutURL succeeds, so an
		// invoice from this failed call could never have been offered for payment.
		if s.telegram != nil || errors.Is(err, ErrCheckoutRejected) {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if releaseErr := s.orders.ReleaseCheckout(cleanupCtx, orderID); releaseErr != nil {
				s.log.Error(cleanupCtx, releaseErr, slog.String("order_id", orderID))
			}
		} else {
			s.log.Info(ctx, "checkout needs reconciliation", slog.String("order_id", orderID))
		}
		return "", err
	}
	if err := s.orders.SaveCheckoutURL(ctx, orderID, url); err != nil {
		s.log.Error(ctx, err, slog.String("order_id", orderID))
		return "", apperrors.Wrap(apperrors.CodeInternal, "failed to save checkout link", err)
	}
	return url, nil
}

func (s *Service) startCheckout(ctx context.Context, userID user.ID, plan Plan, orderID string) (string, error) {
	paymentID := idgen.New()
	currency := plan.Currency
	if currency == "" {
		currency = "RUB"
	}
	amount := plan.AmountRUB
	periodDays := plan.PeriodDays

	if s.telegram != nil {
		payment := &subscription.Payment{
			ID:         paymentID,
			UserID:     string(userID),
			ProviderID: paymentID,
			OrderID:    orderID,
			AmountRUB:  amount,
			PeriodDays: periodDays,
			Status:     subscription.PaymentPending,
			CreatedAt:  s.clock.Now(),
			Provider:   "telegram",
			Currency:   "XTR",
			Tariff:     plan.Code,
		}
		if err := s.payments.Create(ctx, payment); err != nil {
			s.log.Error(ctx, err)
			return "", apperrors.Wrap(apperrors.CodeInternal, "failed to record pending payment", err)
		}
		link, err := s.telegram.CreateInvoiceForPayment(ctx, paymentID, plan.Title, int(amount))
		if err == nil && link == "" {
			err = errors.New("telegram returned an empty invoice link")
		}
		if err != nil {
			s.log.Error(ctx, err)
			return "", apperrors.Wrap(apperrors.CodePaymentFailed, "failed to create telegram invoice", err)
		}
		s.log.Info(ctx, "telegram invoice created",
			slog.String("payment_id", paymentID),
			slog.String("order_id", orderID),
			slog.String("plan", plan.Code),
			slog.Int64("stars", amount),
		)
		return link, nil
	}

	id, confURL, err := s.provider.CreatePayment(ctx, string(userID), plan.AmountRUB, "StreamPass "+plan.Title)
	if err != nil {
		s.log.Error(ctx, err)
		return "", apperrors.Wrap(apperrors.CodePaymentFailed, "failed to create payment", err)
	}
	payment := &subscription.Payment{
		ID:         paymentID,
		UserID:     string(userID),
		ProviderID: id,
		OrderID:    orderID,
		AmountRUB:  amount,
		PeriodDays: periodDays,
		Status:     subscription.PaymentPending,
		CreatedAt:  s.clock.Now(),
		Provider:   s.providerName(),
		Currency:   currency,
		Tariff:     plan.Code,
	}
	if err := s.payments.Create(ctx, payment); err != nil {
		s.log.Error(ctx, err)
		return "", apperrors.Wrap(apperrors.CodeInternal, "failed to record pending payment", err)
	}

	return confURL, nil
}

func (s *Service) providerName() string {
	type named interface{ Name() string }
	if n, ok := s.provider.(named); ok {
		return n.Name()
	}
	return "yookassa"
}

// HandlePlategaUpdate verifies the stored payment against a Platega callback.
func (s *Service) HandlePlategaUpdate(ctx context.Context, providerPaymentID string, amount float64) error {
	return s.handleWebhook(ctx, "platega", providerPaymentID, &amount)
}

// HandleWebhook processes a payment-provider notification.
func (s *Service) HandleWebhook(ctx context.Context, providerPaymentID string) error {
	return s.handleWebhook(ctx, "yookassa", providerPaymentID, nil)
}

func (s *Service) handleWebhook(ctx context.Context, name, providerPaymentID string, amount *float64) error {
	payment, err := s.payments.FindByProviderID(ctx, providerPaymentID)
	if err != nil {
		return err
	}
	if payment.Status == subscription.PaymentRefunded {
		return nil
	}

	storedProvider := payment.Provider
	if storedProvider == "" {
		storedProvider = "yookassa"
	}
	if storedProvider != name || (amount != nil && (*amount != float64(payment.AmountRUB) || payment.Currency != "RUB")) {
		return apperrors.New(apperrors.CodeInvalidInput, "callback does not match payment")
	}
	provider := s.webhookProviders[name]
	if provider == nil && s.providerName() == name {
		provider = s.provider
	}
	if provider == nil {
		return apperrors.New(apperrors.CodePaymentFailed, "payment provider is not configured")
	}
	status, err := provider.FetchPaymentStatus(ctx, providerPaymentID)
	if err != nil {
		s.log.Error(ctx, err)
		return apperrors.Wrap(apperrors.CodePaymentFailed, "failed to confirm payment status with provider", err)
	}
	if status == PaymentStatusPending && name == "platega" {
		return apperrors.New(apperrors.CodeUnavailable, "payment confirmation is pending")
	}
	if status == PaymentStatusRefunded {
		return s.RecordRefund(ctx, payment.ID)
	}
	if status == PaymentStatusCanceled {
		return s.payments.CancelPending(ctx, payment.ID)
	}
	if status != PaymentStatusSucceeded {
		return nil
	}

	_, _, err = s.payments.Credit(ctx, payment.ID, "", nil, s.clock.Now())
	return err
}

// RecordRefund applies an already verified full reversal without initiating a refund.
func (s *Service) RecordRefund(ctx context.Context, paymentID string) error {
	reconciled, err := s.payments.Refund(ctx, paymentID, s.clock.Now())
	if err == nil && !reconciled {
		s.log.Info(ctx, "refund on historical payment requires entitlement review", slog.String("payment_id", paymentID))
	}
	return err
}

// ActivateByPaymentID credits a pending payment found by our payment id
// (Telegram invoice payload). Idempotent.
func (s *Service) ActivateByPaymentID(ctx context.Context, paymentID, chargeID string, tgUserID *int64) (activeUntil time.Time, err error) {
	payment, err := s.payments.FindByID(ctx, paymentID)
	if err != nil {
		return time.Time{}, err
	}
	if payment.Provider != "telegram" && payment.Provider != "usdt" {
		return time.Time{}, apperrors.New(apperrors.CodeInvalidInput, "unexpected payment provider")
	}
	until, credited, err := s.payments.Credit(ctx, payment.ID, chargeID, tgUserID, s.clock.Now())
	if err == nil && credited && payment.Provider == "telegram" && s.telegram != nil {
		s.telegram.MarkSucceededCharge(payment.ProviderID)
	}
	return until, err
}

// GetSubscription implements "GET /subscription".
func (s *Service) GetSubscription(ctx context.Context, userID user.ID) (subscription.Info, error) {
	u, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return subscription.Info{}, err
	}
	info := subscription.DeriveInfo(subscription.EntitlementInput{
		ActiveUntil: u.SubscriptionActiveUntil,
		TrialEndsAt: u.TrialEndsAt,
		Source:      u.EntitlementSource,
		PlanCode:    u.PlanCode,
		CanceledAt:  u.SubscriptionCanceledAt,
		Now:         s.clock.Now(),
	})
	if u.IsBanned() {
		info.AccessAllowed = false
	} else {
		info.ReferralCode = u.ReferralCode
	}
	return info, nil
}

func (s *Service) RotateReferralCode(ctx context.Context, userID user.ID) (string, error) {
	u, err := s.users.FindByID(ctx, userID)
	if err != nil {
		return "", err
	}
	if u.IsBanned() {
		return "", apperrors.New(apperrors.CodeForbidden, "account is blocked")
	}
	return s.users.RotateReferralCode(ctx, userID)
}

// ListPayments implements "GET /payments" history (E06).
func (s *Service) ListPayments(ctx context.Context, userID user.ID) ([]*subscription.Payment, error) {
	if _, err := s.users.FindByID(ctx, userID); err != nil {
		return nil, err
	}
	return s.payments.ListByUserID(ctx, string(userID))
}

// CancelSubscription implements "отмена" (FS E06 / BILLING-001 CANCELED).
func (s *Service) CancelSubscription(ctx context.Context, userID user.ID) error {
	if _, err := s.users.FindByID(ctx, userID); err != nil {
		return err
	}
	if err := s.users.CancelAutoRenew(ctx, userID, s.clock.Now()); err != nil {
		return err
	}
	s.log.Info(ctx, "subscription cancel recorded (access until active_until)")
	return nil
}

// PaymentsRepo exposes the payment repository for Telegram/USDT modules.
func (s *Service) PaymentsRepo() subscription.PaymentRepository { return s.payments }

// UsersRepo exposes users for Telegram/USDT modules.
func (s *Service) UsersRepo() user.Repository { return s.users }

// ClockNow returns current time.
func (s *Service) ClockNow() time.Time { return s.clock.Now() }
