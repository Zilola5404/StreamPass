import 'dart:async';

import 'package:flutter/material.dart';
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
    final pay = find.widgetWithText(ElevatedButton, 'Перейти к оплате');
    await tester.scrollUntilVisible(pay, 120);
    final button = tester.widget<ElevatedButton>(
      pay,
    );
    expect(button.onPressed, isNotNull);
  });
}
