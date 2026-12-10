package payments

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	billingsvc "streampass/backend/internal/application/billing"
	"streampass/backend/internal/domain/subscription"
	"streampass/backend/internal/domain/user"
	tg "streampass/backend/internal/infrastructure/payment/telegram"
	apperrors "streampass/shared/errors"
	"streampass/shared/logger"
)

// Service handles Telegram Stars payment events.
type Service struct {
	billing  *billingsvc.Service
	bot      *tg.Client
	payments subscription.PaymentRepository
	plans    []tg.StarsPlan
	log      *logger.Logger
}

// NewService wires Telegram payment helpers.
func NewService(
	billing *billingsvc.Service,
	bot *tg.Client,
	payments subscription.PaymentRepository,
	plans []tg.StarsPlan,
	log *logger.Logger,
) *Service {
	return &Service{
		billing:  billing,
		bot:      bot,
		payments: payments,
		plans:    plans,
		log:      log.With("payments"),
	}
}

// HandleTelegramUpdate processes a Bot API update (Stars + /buy).
func (s *Service) HandleTelegramUpdate(ctx context.Context, upd tg.Update) error {
	if upd.PreCheckoutQuery != nil {
		return s.handlePreCheckout(ctx, upd.PreCheckoutQuery)
	}
	if upd.Message != nil && upd.Message.SuccessfulPayment != nil {
		return s.handleSuccessfulPayment(ctx, upd.Message)
	}
	if upd.Message != nil && upd.Message.RefundedPayment != nil {
		return s.handleRefundedPayment(ctx, upd.Message.RefundedPayment)
	}
	if upd.Message != nil && strings.HasPrefix(strings.TrimSpace(upd.Message.Text), "/buy") {
		return s.handleBuy(ctx, upd.Message)
	}
	if upd.CallbackQuery != nil && strings.HasPrefix(upd.CallbackQuery.Data, "buy:") {
		return s.handleBuyCallback(ctx, upd.CallbackQuery)
	}
	return nil
}

func (s *Service) handlePreCheckout(ctx context.Context, q *tg.PreCheckoutQuery) error {
	if s.bot == nil || !s.bot.Enabled() {
		return nil
	}
	payment, err := s.payments.FindByID(ctx, q.InvoicePayload)
	ok := err == nil && matchesTelegramInvoice(payment, q.Currency, q.TotalAmount) &&
		payment.UserID != "" && payment.Status == subscription.PaymentPending
	errMsg := ""
	if !ok {
		errMsg = "Счёт недействителен. Создайте новый счёт в StreamPass."
	}
	return s.bot.AnswerPreCheckoutQuery(ctx, q.ID, ok, errMsg)
}

func matchesTelegramInvoice(payment *subscription.Payment, currency string, amount int) bool {
	return payment != nil && payment.Provider == "telegram" && payment.Currency == "XTR" &&
		currency == payment.Currency && amount > 0 && int64(amount) == payment.AmountRUB
}

func (s *Service) handleRefundedPayment(ctx context.Context, refund *tg.RefundedPayment) error {
	payment, err := s.payments.FindByID(ctx, refund.InvoicePayload)
	if err != nil {
		return err
	}
	if !matchesTelegramInvoice(payment, refund.Currency, refund.TotalAmount) || refund.TelegramPaymentChargeID == "" {
		return apperrors.New(apperrors.CodeInvalidInput, "telegram refund does not match invoice")
	}
	if payment.Status == subscription.PaymentPending {
		return apperrors.New(apperrors.CodeUnavailable, "original Telegram payment has not settled")
	}
	if payment.TxHash != refund.TelegramPaymentChargeID {
		return apperrors.New(apperrors.CodeInvalidInput, "telegram refund charge does not match payment")
	}
	return s.billing.RecordRefund(ctx, payment.ID)
}

func (s *Service) handleSuccessfulPayment(ctx context.Context, msg *tg.Message) error {
	sp := msg.SuccessfulPayment
	payment, err := s.payments.FindByID(ctx, sp.InvoicePayload)
	if err != nil {
		return err
	}
	if !matchesTelegramInvoice(payment, sp.Currency, sp.TotalAmount) || sp.TelegramPaymentChargeID == "" {
		return apperrors.New(apperrors.CodeInvalidInput, "telegram payment does not match invoice")
	}
	if payment.Status == subscription.PaymentRefunded {
		return nil
	}
	var tgUID *int64
	if msg.From != nil {
		id := msg.From.ID
		tgUID = &id
	}
	until, err := s.billing.ActivateByPaymentID(ctx, sp.InvoicePayload, sp.TelegramPaymentChargeID, tgUID)
	if err != nil {
		s.log.Error(ctx, err)
		return err
	}
	if s.bot != nil && msg.Chat != nil && !until.IsZero() {
		text := fmt.Sprintf("Оплата получена. Подписка активирована до %02d.%02d.%04d.",
			until.Day(), int(until.Month()), until.Year())
		_ = s.bot.SendMessage(ctx, msg.Chat.ID, text)
	}
	s.log.Info(ctx, "telegram successful_payment",
		slog.String("payload", sp.InvoicePayload),
		slog.String("charge", sp.TelegramPaymentChargeID),
	)
	return nil
}

func (s *Service) handleBuy(ctx context.Context, msg *tg.Message) error {
	if s.bot == nil || msg.Chat == nil {
		return nil
	}
	var b strings.Builder
	b.WriteString("Тарифы StreamPass (Telegram Stars):\n")
	for _, p := range s.plans {
		b.WriteString(fmt.Sprintf("• %s — %d Stars\n", p.Title, p.Stars))
	}
	b.WriteString("\nОплатите в приложении: Подписка → Оплатить через Telegram.\n")
	b.WriteString("Или откройте https://194-150-220-106.nip.io/pay/")
	return s.bot.SendMessage(ctx, msg.Chat.ID, b.String())
}

func (s *Service) handleBuyCallback(ctx context.Context, q *tg.CallbackQuery) error {
	_ = ctx
	_ = q
	return nil
}

// CreateTelegramInvoice is POST /payments/telegram/create (optional public helper).
func (s *Service) CreateTelegramInvoice(ctx context.Context, userID user.ID, tariff string) (string, error) {
	return s.billing.CreatePayment(ctx, userID, tariff)
}
