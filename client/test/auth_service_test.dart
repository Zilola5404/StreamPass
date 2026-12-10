import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:streampass/services/auth_service.dart';
import 'package:streampass/services/token_storage.dart';

class _ThrowingClient extends http.BaseClient {
  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) {
    throw http.ClientException('offline');
  }
}

class _MockClient extends http.BaseClient {
  _MockClient(this.handler);
  final Future<http.Response> Function(http.BaseRequest request) handler;

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    final res = await handler(request);
    return http.StreamedResponse(
      Stream.value(res.bodyBytes),
      res.statusCode,
      headers: res.headers,
      request: request,
    );
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('login returns a friendly error when the backend is unreachable', () async {
    final service = AuthService(
      baseUrl: 'https://example.com',
      client: _ThrowingClient(),
      tokenStorage: TokenStorage.inMemory(),
    );

    final result = await service.login('test@example.com', 'secret');

    expect(result.success, isFalse);
    expect(result.error, contains('Сервис временно недоступен'));
  });

  test('refreshSession stores the rotated refresh token for the next request', () async {
    var expectedRefresh = 'refresh-abc';
    final client = _MockClient((request) async {
      expect(request.url.path, endsWith('/refresh'));
      expect(request.headers['x-streampass-refresh'], 'rotate');
      expect(jsonDecode((request as http.Request).body)['refresh_token'], expectedRefresh);
      expectedRefresh = '$expectedRefresh-next';
      return http.Response(
        jsonEncode({
          'access_token': 'new-access',
          'access_expires_at': '2099-01-01T00:00:00Z',
          'refresh_token': expectedRefresh,
        }),
        200,
        headers: {'content-type': 'application/json'},
      );
    });

    final service = AuthService(
      baseUrl: 'https://example.com/api/v1',
      client: client,
      tokenStorage: TokenStorage.inMemory({
        'sp_refresh_token': 'refresh-abc',
        'sp_access_token': 'expired-access',
      }),
    );
    final ok = await service.refreshSession();

    expect(ok, isTrue);
    expect(await service.storedToken, 'new-access');
    expect(await service.storedRefreshToken, 'refresh-abc-next');
    expect(await service.refreshSession(), isTrue);
    expect(await service.storedRefreshToken, 'refresh-abc-next-next');
  });

  test('concurrent refresh calls share one POST /refresh', () async {
    var refreshCalls = 0;
    final client = _MockClient((request) async {
      refreshCalls++;
      await Future<void>.delayed(const Duration(milliseconds: 50));
      return http.Response(
        jsonEncode({
          'access_token': 'new-access-$refreshCalls',
          'access_expires_at': '2099-01-01T00:00:00Z',
        }),
        200,
        headers: {'content-type': 'application/json'},
      );
    });

    final service = AuthService(
      baseUrl: 'https://example.com/api/v1',
      client: client,
      tokenStorage: TokenStorage.inMemory({
        'sp_refresh_token': 'refresh-abc',
        'sp_access_token': 'expired-access',
      }),
    );
    final results = await Future.wait([
      service.refreshSession(),
      service.refreshSession(),
    ]);

    expect(results, everyElement(isTrue));
    expect(refreshCalls, 1);
    expect(await service.storedRefreshToken, 'refresh-abc');
  });

  test('account deletion sends the current password and clears the session', () async {
    final service = AuthService(
      baseUrl: 'https://example.com/api/v1',
      client: _MockClient((request) async {
        expect(request.method, 'DELETE');
        expect(request.url.path, endsWith('/me'));
        expect(jsonDecode((request as http.Request).body), {
          'current_password': 'current-pass',
        });
        return http.Response('', 204);
      }),
      tokenStorage: TokenStorage.inMemory({
        'sp_refresh_token': 'refresh-abc',
        'sp_access_token': 'access-abc',
        'sp_access_expires_at': '2099-01-01T00:00:00Z',
      }),
    );

    expect((await service.deleteAccount('current-pass')).success, isTrue);
    expect(await service.storedRefreshToken, isNull);
  });

  test('ensureValidSession refreshes when access token expiry passed', () async {
    final client = _MockClient((request) async {
      return http.Response(
        jsonEncode({
          'access_token': 'fresh-access',
          'access_expires_at': '2099-01-01T00:00:00Z',
        }),
        200,
        headers: {'content-type': 'application/json'},
      );
    });

    final service = AuthService(
      baseUrl: 'https://example.com/api/v1',
      client: client,
      tokenStorage: TokenStorage.inMemory({
        'sp_refresh_token': 'refresh-abc',
        'sp_access_token': 'old-access',
        'sp_access_expires_at': '2020-01-01T00:00:00Z',
      }),
    );
    final ok = await service.ensureValidSession();

    expect(ok, isTrue);
    expect(await service.storedToken, 'fresh-access');
  });
}
