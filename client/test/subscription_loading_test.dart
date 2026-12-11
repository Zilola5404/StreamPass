import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:streampass/screens/subscription_screen.dart';
import 'package:streampass/services/auth_service.dart';
import 'package:streampass/services/streampass_api.dart';

class _DelayedBillingApi extends StreamPassApi {
  _DelayedBillingApi()
      : super(
          baseUrl: 'https://example.invalid',
          authService: AuthService(baseUrl: 'https://example.invalid'),
        );

  final status = Completer<SubscriptionInfo>();
  final payments = Completer<List<PaymentRecord>>();
  final plans = Completer<List<PlanInfo>>();

  @override
  Future<SubscriptionInfo> fetchSubscription() => status.future;

  @override
  Future<List<PaymentRecord>> fetchPayments() => payments.future;

  @override
  Future<List<PlanInfo>> fetchPlans() => plans.future;

  @override
  Future<({bool available, bool enabled})> fetchSubscriptionReminders() async =>
      (available: false, enabled: false);
}

class _CheckoutBillingApi extends _DelayedBillingApi {
  List<PaymentRecord> receipts = const [];

  @override
  Future<String> createOrder(String planCode) async => 'current-order';

  @override
  Future<String> createPayment(
          {String planCode = 'personal_basic', String? orderId}) async =>
      'https://t.me/stream_example';

  @override
  Future<List<PaymentRecord>> fetchPayments() async => receipts;
}

class _ReminderBillingApi extends _DelayedBillingApi {
  bool enabled = false;

  @override
  Future<({bool available, bool enabled})> fetchSubscriptionReminders() async =>
      (available: true, enabled: enabled);

  @override
  Future<void> setSubscriptionReminders(bool enabled) async {
    this.enabled = enabled;
  }
}

void main() {
  testWidgets('Paid cards render before billing requests finish',
      (tester) async {
    final api = _DelayedBillingApi();
    await tester.pumpWidget(MaterialApp(home: SubscriptionScreen(api: api)));

    expect(find.text('На день'), findsOneWidget);
    expect(find.text('Уточняем цену…'), findsWidgets);

    api.plans.complete(const [
      PlanInfo(code: 'daily', title: 'На день', amountRub: 49, periodDays: 1),
    ]);
    await tester.pump();

    expect(find.text('49 ₽ / день'), findsOneWidget);
    expect(find.bySemanticsLabel(RegExp(r'На день, .*49 ₽ / день')),
        findsOneWidget);
    final pay = find.widgetWithText(ElevatedButton, 'Перейти к оплате');
    await tester.scrollUntilVisible(pay, 120);
    final button = tester.widget<ElevatedButton>(
      pay,
    );
    expect(button.onPressed, isNotNull);
  });

  testWidgets('Checkout only confirms success for its own order',
      (tester) async {
    const channel = MethodChannel('plugins.flutter.io/url_launcher');
    final messenger = tester.binding.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(channel, (_) async => true);
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));

    final api = _CheckoutBillingApi()
      ..receipts = const [
        PaymentRecord(
          orderId: 'old-order',
          id: 'old-payment',
          amountRub: 15,
          periodDays: 1,
          status: 'SUCCEEDED',
        )
      ];
    api.plans.complete(const [
      PlanInfo(
          code: 'daily',
          title: 'На день',
          amountRub: 15,
          periodDays: 1,
          currency: 'XTR'),
    ]);
    await tester.pumpWidget(MaterialApp(home: SubscriptionScreen(api: api)));
    await tester.pump();
    final pay = find.widgetWithText(ElevatedButton, 'Оплатить через Telegram');
    await tester.scrollUntilVisible(pay, 120);
    await tester.tap(pay);
    await tester.pump();

    expect(find.text('Оплата подтверждена'), findsNothing);
    final refresh = find.widgetWithText(TextButton, 'Обновить статус оплаты');
    expect(refresh, findsOneWidget);
    await tester.ensureVisible(refresh);
    api.receipts = const [
      PaymentRecord(
        orderId: 'current-order',
        id: 'current-payment',
        amountRub: 15,
        periodDays: 1,
        status: 'SUCCEEDED',
      )
    ];
    await tester.tap(refresh);
    await tester.pump();
    expect(find.text('Оплата подтверждена'), findsOneWidget);
  });

  testWidgets('Expiry reminder is visible and email is opt-in', (tester) async {
    final api = _ReminderBillingApi();
    api.status.complete(SubscriptionInfo(
      isActive: true,
      status: 'TRIAL',
      activeUntil: DateTime.now().add(const Duration(hours: 5)),
    ));
    api.plans.complete(const []);
    api.payments.complete(const []);
    await tester.pumpWidget(MaterialApp(home: SubscriptionScreen(api: api)));
    await tester.pump();
    final toggle = find.widgetWithText(SwitchListTile, 'Напоминать по email');
    await tester.scrollUntilVisible(toggle, 120);
    expect(tester.widget<SwitchListTile>(toggle).value, isFalse);
    expect(find.text('Пробный доступ закончится в течение суток.'),
        findsOneWidget);
    await tester.tap(toggle);
    await tester.pump();
    expect(api.enabled, isTrue);
    expect(tester.widget<SwitchListTile>(toggle).value, isTrue);
  });
}
