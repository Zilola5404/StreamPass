package payments

import (
	"testing"

	"streampass/backend/internal/domain/subscription"
)

func TestMatchesTelegramInvoice(t *testing.T) {
	invoice := &subscription.Payment{Provider: "telegram", Currency: "XTR", AmountRUB: 499}
	for _, tc := range []struct {
		name     string
		payment  *subscription.Payment
		currency string
		amount   int
		want     bool
	}{
		{"exact", invoice, "XTR", 499, true},
		{"different amount", invoice, "XTR", 498, false},
		{"different currency", invoice, "RUB", 499, false},
		{"unknown invoice", nil, "XTR", 499, false},
		{"different provider", &subscription.Payment{Provider: "yookassa", Currency: "XTR", AmountRUB: 499}, "XTR", 499, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchesTelegramInvoice(tc.payment, tc.currency, tc.amount); got != tc.want {
				t.Fatalf("matchesTelegramInvoice = %v, want %v", got, tc.want)
			}
		})
	}
}
