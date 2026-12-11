import 'dart:async';
import 'dart:convert';

import 'package:http/http.dart' as http;

import 'api_timeouts.dart';
import 'connection_log.dart';
import 'device_identity.dart';
import 'token_storage.dart';

/// Wraps POST /register, POST /login, POST /logout, POST /refresh and local token storage.
/// Endpoints per StreamPass API spec section 13.
class AuthService {
  final String baseUrl; // e.g. https://api.streampass.com/api/v1
  final http.Client _client;
  final TokenStorage _tokens;
  final DeviceIdentity _device;

  AuthService({
    required this.baseUrl,
    http.Client? client,
    TokenStorage? tokenStorage,
    DeviceIdentity? deviceIdentity,
  })  : _client = client ?? TimedHttpClient(),
        _tokens = tokenStorage ?? TokenStorage.secure(),
        _device = deviceIdentity ?? DeviceIdentity(storage: tokenStorage);
  static final _log = ConnectionLog.instance;

  String get apiBaseUrl => baseUrl.endsWith('/api/v1') ? baseUrl : '$baseUrl/api/v1';

  static const _tokenKey = 'sp_access_token';
  static const _legacyTokenKey = 'sp_jwt_token';
  static const _refreshKey = 'sp_refresh_token';
  static const _accessExpiresKey = 'sp_access_expires_at';

  static const _sessionKeys = [_tokenKey, _legacyTokenKey, _refreshKey, _accessExpiresKey];

  Future<String?> get storedToken async =>
      await _tokens.read(_tokenKey) ?? await _tokens.read(_legacyTokenKey);

  Future<String?> get storedRefreshToken async => _tokens.read(_refreshKey);

  Future<DateTime?> get storedAccessExpiresAt async {
    final raw = await _tokens.read(_accessExpiresKey);
    return raw != null ? DateTime.tryParse(raw) : null;
  }

  /// True when a refresh token exists locally (access token may still be expired).
  Future<bool> get hasSession async => (await storedRefreshToken) != null;

  Future<bool> get isLoggedIn async => await ensureValidSession();

  /// Returns a usable access token, refreshing proactively when near expiry.
  Future<String?> getValidAccessToken() async {
    if (!await ensureValidSession()) return null;
    return storedToken;
  }

  Future<bool>? _refreshInFlight;

  /// Ensures the access token is valid; refreshes using the refresh token when needed.
  Future<bool> ensureValidSession() async {
    final refresh = await storedRefreshToken;
    if (refresh == null) return false;

    final access = await storedToken;
    final expiresAt = await storedAccessExpiresAt;
    final stillValid = access != null &&
        expiresAt != null &&
        expiresAt.isAfter(DateTime.now().toUtc().add(const Duration(minutes: 1)));

    if (stillValid) return true;
    _log.info('auth', 'access token stale, calling POST /refresh');
    return _refreshSessionDeduped();
  }

  Future<bool> _refreshSessionDeduped() {
    final inFlight = _refreshInFlight;
    if (inFlight != null) return inFlight;

    final future = _refreshSessionImpl();
    _refreshInFlight = future;
    return future.whenComplete(() {
      if (identical(_refreshInFlight, future)) {
        _refreshInFlight = null;
      }
    });
  }

  Future<bool> refreshSession() => _refreshSessionDeduped();

  Future<bool> _refreshSessionImpl() async {
    final refresh = await storedRefreshToken;
    if (refresh == null) {
      _log.warn('auth', 'refresh skipped: no refresh token');
      await clearSession();
      return false;
    }

    try {
      final res = await _client.post(
        Uri.parse('${apiBaseUrl}/refresh'),
        headers: {
          'Content-Type': 'application/json',
          'X-StreamPass-Refresh': 'rotate',
        },
        body: jsonEncode({'refresh_token': refresh}),
      );

      if (res.statusCode != 200) {
        _log.error('auth', 'POST /refresh failed', {'status': '${res.statusCode}'});
        if (res.statusCode == 401 || res.statusCode == 403) {
          await clearSession();
        }
        return false;
      }

      final body = _decodeBody(res.body) as Map<String, dynamic>?;
      final token = body?['access_token'] as String?;
      if (token == null) {
        await clearSession();
        return false;
      }

      final replacement = body?['refresh_token'] as String?;
      if (replacement != null && replacement.isNotEmpty) {
        await _tokens.write(_refreshKey, replacement);
      }
      await _tokens.write(_tokenKey, token);
      await _tokens.remove(_legacyTokenKey);
      final expiresRaw = body?['access_expires_at'] as String?;
      if (expiresRaw != null) {
        await _tokens.write(_accessExpiresKey, expiresRaw);
      }
      _log.info('auth', 'access token refreshed');
      return true;
    } catch (e) {
      _log.warn('auth', 'refresh network error', {'error': '$e'});
      // Network failure — keep session so a retry can succeed later.
      return (await storedToken) != null;
    }
  }

  Future<void> clearSession() async {
    await _tokens.clearKeys(_sessionKeys);
  }

  Future<AuthResult> login(String email, String password) async {
    try {
      final deviceId = await _device.deviceId();
      final deviceName = await _device.deviceName();
      final res = await _client.post(
        Uri.parse('${apiBaseUrl}/login'),
        headers: {'Content-Type': 'application/json'},
        body: jsonEncode({
          'email': email,
          'password': password,
          'device_id': deviceId,
          'device_name': deviceName,
        }),
      );
      return _handleAuthResponse(res);
    } catch (_) {
      return AuthResult(success: false, error: 'Сервис временно недоступен. Проверьте подключение к серверу.');
    }
  }

  Future<AuthResult> register(String email, String password, {String referralCode = ''}) async {
    try {
      final deviceId = await _device.deviceId();
      final deviceName = await _device.deviceName();
      final res = await _client.post(
        Uri.parse('${apiBaseUrl}/register'),
        headers: {'Content-Type': 'application/json'},
        body: jsonEncode({
          'email': email,
          'password': password,
          if (referralCode.isNotEmpty) 'referral_code': referralCode,
          'device_id': deviceId,
          'device_name': deviceName,
        }),
      );
      return _handleAuthResponse(res);
    } catch (_) {
      return AuthResult(success: false, error: 'Сервис временно недоступен. Проверьте подключение к серверу.');
    }
  }

  Future<void> logout() async {
    final refresh = await storedRefreshToken;
    if (refresh != null) {
      try {
        await _client.post(
          Uri.parse('${apiBaseUrl}/logout'),
          headers: {'Content-Type': 'application/json'},
          body: jsonEncode({'refresh_token': refresh}),
        );
      } catch (_) {
        // ignore logout errors and clear local state anyway
      }
    }
    await clearSession();
  }

  /// Requests a recovery email without revealing whether the account exists.
  Future<ForgotPasswordResult> forgotPassword(String email) async {
    try {
      final res = await _client.post(
        Uri.parse('${apiBaseUrl}/password/forgot'),
        headers: {'Content-Type': 'application/json'},
        body: jsonEncode({'email': email.trim()}),
      );
      if (res.statusCode != 200) {
        return ForgotPasswordResult(success: false, message: _errorMessage(res));
      }
      final body = _decodeBody(res.body) as Map<String, dynamic>?;
      return ForgotPasswordResult(
        success: true,
        message: (body?['message'] as String?) ??
            'Если аккаунт с таким адресом существует, инструкции отправлены.',
        deliveryAvailable: body?['delivery_available'] == true,
      );
    } catch (_) {
      return ForgotPasswordResult(
        success: false,
        message: 'Сервис временно недоступен. Проверьте подключение к серверу.',
      );
    }
  }

  Future<AuthResult> resetPassword(String token, String newPassword) async {
    try {
      final res = await _client.post(
        Uri.parse('${apiBaseUrl}/password/reset'),
        headers: {'Content-Type': 'application/json'},
        body: jsonEncode({'token': token, 'new_password': newPassword}),
      );
      if (res.statusCode == 204 || res.statusCode == 200) {
        return AuthResult(success: true);
      }
      return AuthResult(success: false, error: _errorMessage(res));
    } catch (_) {
      return AuthResult(
        success: false,
        error: 'Сервис временно недоступен. Проверьте подключение к серверу.',
      );
    }
  }

  Future<UserProfile?> fetchProfile() async {
    if (!await ensureValidSession()) return null;
    final token = await storedToken;
    if (token == null) return null;
    final res = await _client.get(
      Uri.parse('${apiBaseUrl}/me'),
      headers: {
        'Content-Type': 'application/json',
        'Authorization': 'Bearer $token',
      },
    );
    if (res.statusCode != 200) return null;
    final body = _decodeBody(res.body) as Map<String, dynamic>?;
    if (body == null) return null;
    return UserProfile.fromJson(body);
  }

  Future<DeviceList?> fetchDevices() async {
    if (!await ensureValidSession()) return null;
    final token = await storedToken;
    if (token == null) return null;
    final res = await _client.get(
      Uri.parse('${apiBaseUrl}/me/devices'),
      headers: {
        'Content-Type': 'application/json',
        'Authorization': 'Bearer $token',
      },
    );
    if (res.statusCode != 200) return null;
    final body = _decodeBody(res.body) as Map<String, dynamic>?;
    if (body == null) return null;
    return DeviceList.fromJson(body);
  }

  Future<String> localDeviceId() => _device.deviceId();

  Future<AuthResult> revokeDevice(String deviceRowId) async {
    if (!await ensureValidSession()) {
      return AuthResult(success: false, error: 'Сессия истекла. Войдите снова.');
    }
    final token = await storedToken;
    try {
      final res = await _client.delete(
        Uri.parse('${apiBaseUrl}/me/devices/$deviceRowId'),
        headers: {
          'Content-Type': 'application/json',
          'Authorization': 'Bearer $token',
        },
      );
      if (res.statusCode == 204 || res.statusCode == 200) {
        return AuthResult(success: true);
      }
      return AuthResult(success: false, error: _errorMessage(res));
    } catch (_) {
      return AuthResult(
        success: false,
        error: 'Сервис временно недоступен. Проверьте подключение к серверу.',
      );
    }
  }

  Future<AuthResult> changePassword(String currentPassword, String newPassword) async {
    if (!await ensureValidSession()) {
      return AuthResult(success: false, error: 'Сессия истекла. Войдите снова.');
    }
    final token = await storedToken;
    try {
      final res = await _client.put(
        Uri.parse('${apiBaseUrl}/me/password'),
        headers: {
          'Content-Type': 'application/json',
          'Authorization': 'Bearer $token',
        },
        body: jsonEncode({
          'current_password': currentPassword,
          'new_password': newPassword,
        }),
      );
      if (res.statusCode == 204 || res.statusCode == 200) {
        await clearSession();
        return AuthResult(success: true);
      }
      return AuthResult(success: false, error: _errorMessage(res));
    } catch (_) {
      return AuthResult(
        success: false,
        error: 'Сервис временно недоступен. Проверьте подключение к серверу.',
      );
    }
  }

  Future<AuthResult> deleteAccount(String password) async {
    if (!await ensureValidSession()) {
      return AuthResult(success: false, error: 'Сессия истекла. Войдите снова.');
    }
    final token = await storedToken;
    try {
      final res = await _client.delete(
        Uri.parse('${apiBaseUrl}/me'),
        headers: {
          'Content-Type': 'application/json',
          'Authorization': 'Bearer $token',
        },
        body: jsonEncode({'current_password': password}),
      );
      if (res.statusCode == 204 || res.statusCode == 200) {
        await clearSession();
        return AuthResult(success: true);
      }
      return AuthResult(success: false, error: _errorMessage(res));
    } catch (_) {
      return AuthResult(
        success: false,
        error: 'Сервис временно недоступен. Проверьте подключение к серверу.',
      );
    }
  }

  Future<AuthResult> _handleAuthResponse(http.Response res) async {
    if (res.statusCode != 200 && res.statusCode != 201) {
      return AuthResult(success: false, error: _errorMessage(res));
    }

    final body = _decodeBody(res.body) as Map<String, dynamic>?;
    if (body == null) {
      return AuthResult(success: false, error: 'Некорректный ответ сервера');
    }

    final token = body['access_token'] as String? ?? body['token'] as String?;
    final refresh = body['refresh_token'] as String?;

    if (token == null) {
      return AuthResult(success: false, error: 'Некорректный ответ сервера');
    }

    await _tokens.write(_tokenKey, token);
    await _tokens.remove(_legacyTokenKey);
    if (refresh != null) {
      await _tokens.write(_refreshKey, refresh);
    }
    final expiresRaw = body['access_expires_at'] as String?;
    if (expiresRaw != null) {
      await _tokens.write(_accessExpiresKey, expiresRaw);
    }

    return AuthResult(success: true, token: token, refreshToken: refresh);
  }

  String _errorMessage(http.Response res) {
    var message = 'Не удалось выполнить вход';
    try {
      final body = _decodeBody(res.body);
      if (body is Map<String, dynamic>) {
        final error = body['error'];
        if (error is Map<String, dynamic>) {
          message = error['message'] as String? ?? message;
        } else {
          message = body['message'] as String? ?? message;
        }
      }
    } catch (_) {
      // Keep the fallback message if decoding the response fails.
    }
    return message;
  }

  dynamic _decodeBody(String body) {
    if (body.trim().isEmpty) return null;
    return jsonDecode(body);
  }
}

class AuthResult {
  final bool success;
  final String? token;
  final String? refreshToken;
  final String? error;
  AuthResult({
    required this.success,
    this.token,
    this.refreshToken,
    this.error,
  });
}

class ForgotPasswordResult {
  final bool success;
  final String message;
  final bool deliveryAvailable;
  ForgotPasswordResult({
    required this.success,
    required this.message,
    this.deliveryAvailable = false,
  });
}

class UserProfile {
  final String email;
  final DateTime? createdAt;
  final DateTime? subscriptionActiveUntil;

  const UserProfile({
    required this.email,
    this.createdAt,
    this.subscriptionActiveUntil,
  });

  factory UserProfile.fromJson(Map<String, dynamic> json) => UserProfile(
        email: json['email'] as String? ?? '',
        createdAt: DateTime.tryParse(json['created_at'] as String? ?? ''),
        subscriptionActiveUntil:
            DateTime.tryParse(json['subscription_active_until'] as String? ?? ''),
      );
}

class RegisteredDevice {
  final String id;
  final String deviceId;
  final String name;
  final DateTime? lastSeenAt;

  const RegisteredDevice({
    required this.id,
    required this.deviceId,
    required this.name,
    this.lastSeenAt,
  });

  factory RegisteredDevice.fromJson(Map<String, dynamic> json) => RegisteredDevice(
        id: json['id'] as String? ?? '',
        deviceId: json['device_id'] as String? ?? '',
        name: json['name'] as String? ?? 'Устройство',
        lastSeenAt: DateTime.tryParse(json['last_seen_at'] as String? ?? ''),
      );
}

class DeviceList {
  final List<RegisteredDevice> devices;
  final int maxDevices;

  const DeviceList({required this.devices, required this.maxDevices});

  factory DeviceList.fromJson(Map<String, dynamic> json) {
    final raw = json['devices'];
    final list = <RegisteredDevice>[];
    if (raw is List) {
      for (final item in raw) {
        if (item is Map<String, dynamic>) {
          list.add(RegisteredDevice.fromJson(item));
        }
      }
    }
    return DeviceList(
      devices: list,
      maxDevices: json['max_devices'] as int? ?? 3,
    );
  }
}

class SessionExpiredException implements Exception {
  final String message;
  SessionExpiredException([this.message = 'Сессия истекла. Войдите снова.']);

  @override
  String toString() => message;
}
