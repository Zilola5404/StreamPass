import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:streampass/screens/settings_screen.dart';
import 'package:streampass/services/auth_service.dart';
import 'package:streampass/services/settings_service.dart';
import 'package:streampass/services/streampass_api.dart';
import 'package:streampass/services/token_storage.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('Support and full relay are public, developer options require seven taps', (tester) async {
    SharedPreferences.setMockInitialValues({
      'sp_network_mode': 'direct_test',
      'sp_mtu': 1280,
      'sp_block_udp443': true,
    });
    final service = SettingsService();
    final initial = await service.load();
    expect(initial.networkMode, 'split');
    expect(initial.mtu, 1400);
    expect(initial.blockUdp443, isFalse);

    await tester.pumpWidget(const MaterialApp(
      home: Scaffold(body: SettingsScreen()),
    ));
    await tester.pumpAndSettle();
    final scroll = find.byType(Scrollable).first;
    await tester.scrollUntilVisible(find.text('Весь трафик через сервер'), 250, scrollable: scroll);
    await tester.ensureVisible(find.text('Весь трафик через сервер'));
    await tester.tap(find.text('Весь трафик через сервер'));
    await tester.pumpAndSettle();
    expect((await service.load()).networkMode, 'full_relay');
    await tester.scrollUntilVisible(find.text('Отправить отчёт в поддержку'), 250, scrollable: scroll);
    expect(find.text('Диагностика разработчика'), findsNothing);
    await tester.ensureVisible(find.text('О приложении'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('О приложении'));
    await tester.pumpAndSettle();
    for (var i = 0; i < 6; i++) {
      await tester.tap(find.text('Версия'));
    }
    expect((await service.load()).developerMode, isFalse);
    await tester.tap(find.text('Версия'));
    await tester.pumpAndSettle();
    expect((await service.load()).developerMode, isTrue);
    await tester.pageBack();
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(find.text('Диагностика разработчика'), 250, scrollable: scroll);
    expect(find.text('Диагностика разработчика'), findsOneWidget);
  });

  testWidgets('Settings shows logout when auth is provided', (tester) async {
    SharedPreferences.setMockInitialValues({});
    await SharedPreferences.getInstance();

    final auth = AuthService(
      baseUrl: 'https://example.invalid/api/v1',
      tokenStorage: TokenStorage.inMemory({
        'sp_refresh_token': 'r',
        'sp_access_token': 'a',
        'sp_access_expires_at': '2099-01-01T00:00:00Z',
      }),
    );
    final api = StreamPassApi(baseUrl: 'https://example.invalid/api/v1', authService: auth);

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: SettingsScreen(api: api, authService: auth),
        ),
      ),
    );
    await tester.pump();
    for (var i = 0; i < 80; i++) {
      await tester.pump(const Duration(milliseconds: 50));
      if (find.text('Автозапуск').evaluate().isNotEmpty) break;
    }

    expect(find.text('Автозапуск'), findsOneWidget);
    await tester.scrollUntilVisible(
      find.text('Выйти'),
      300,
      scrollable: find.byType(Scrollable).first,
    );
    await tester.pump();
    expect(find.text('Выйти'), findsOneWidget);
  });

  test('AuthService.logout clears local session', () async {
    final auth = AuthService(
      baseUrl: 'https://example.invalid/api/v1',
      tokenStorage: TokenStorage.inMemory({
        'sp_refresh_token': 'r',
        'sp_access_token': 'a',
        'sp_access_expires_at': '2099-01-01T00:00:00Z',
      }),
    );

    expect(await auth.hasSession, isTrue);
    await auth.logout();
    expect(await auth.hasSession, isFalse);
    expect(await auth.storedToken, isNull);
  });
}
