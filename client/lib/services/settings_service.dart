import 'dart:convert';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// Persists the toggles from ТЗ §20 ("Настройки"):
/// Автозапуск / Автоподключение / Автовыбор Relay / Исключения /
/// preferred region & server (BL-026) + network diagnostics modes.
class AppSettings {
  final bool autostart;
  final bool autoConnect;
  final bool autoSelectRelay;
  final List<String> exclusions;
  /// Canonical region code (`de`/`nl`/`pl`/`fi`) or empty for any.
  final String preferredRegion;
  /// Concrete relay id when auto-select is off.
  final String preferredServerId;
  /// Extra Android packages excluded from VPN (OS bypass).
  final List<String> bypassPackages;
  /// Upload routing diagnostics to backend (TASK-01).
  final bool diagnosticsEnabled;
  final bool developerMode;
  /// split | full_relay | direct_test | tcp_only
  final String networkMode;
  /// TUN/Hysteria MTU: 1280 | 1350 | 1400
  final int mtu;
  /// Drop UDP/443 so apps fall back to TCP (QUIC off).
  final bool blockUdp443;
  /// System notifications when the tunnel fails unexpectedly (BL-051).
  final bool failureNotifications;
  /// system | light | dark (BL-052).
  final String themeMode;
  /// BCP-47 language tag; MVP supports ru only (BL-052).
  final String languageCode;

  const AppSettings({
    this.autostart = false,
    this.autoConnect = false,
    this.autoSelectRelay = true,
    this.exclusions = const [],
    this.preferredRegion = '',
    this.preferredServerId = '',
    this.bypassPackages = const [],
    this.diagnosticsEnabled = false,
    this.developerMode = false,
    this.networkMode = 'split',
    this.mtu = 1400,
    this.blockUdp443 = false,
    this.failureNotifications = true,
    this.themeMode = 'dark',
    this.languageCode = 'ru',
  });

  AppSettings copyWith({
    bool? autostart,
    bool? autoConnect,
    bool? autoSelectRelay,
    List<String>? exclusions,
    String? preferredRegion,
    String? preferredServerId,
    List<String>? bypassPackages,
    bool? diagnosticsEnabled,
    bool? developerMode,
    String? networkMode,
    int? mtu,
    bool? blockUdp443,
    bool? failureNotifications,
    String? themeMode,
    String? languageCode,
  }) {
    return AppSettings(
      autostart: autostart ?? this.autostart,
      autoConnect: autoConnect ?? this.autoConnect,
      autoSelectRelay: autoSelectRelay ?? this.autoSelectRelay,
      exclusions: exclusions ?? this.exclusions,
      preferredRegion: preferredRegion ?? this.preferredRegion,
      preferredServerId: preferredServerId ?? this.preferredServerId,
      bypassPackages: bypassPackages ?? this.bypassPackages,
      diagnosticsEnabled: diagnosticsEnabled ?? this.diagnosticsEnabled,
      developerMode: developerMode ?? this.developerMode,
      networkMode: networkMode ?? this.networkMode,
      mtu: mtu ?? this.mtu,
      blockUdp443: blockUdp443 ?? this.blockUdp443,
      failureNotifications: failureNotifications ?? this.failureNotifications,
      themeMode: themeMode ?? this.themeMode,
      languageCode: languageCode ?? this.languageCode,
    );
  }

  String get optionsJson => jsonEncode({
        'networkMode': networkMode,
        'mtu': mtu,
        'blockUdp443': blockUdp443 || networkMode == 'tcp_only',
      });
}

class SettingsService {
  static const _kAutostart = 'sp_autostart';
  static const _kAutoConnect = 'sp_auto_connect';
  static const _kAutoRelay = 'sp_auto_relay';
  static const _kExclusions = 'sp_exclusions';
  static const _kPreferredRegion = 'sp_preferred_region';
  static const _kPreferredServer = 'sp_preferred_server';
  static const _kBypassPackages = 'sp_bypass_packages';
  static const _kDiagnostics = 'sp_diagnostics_consent_v2';
  static const _kDeveloperMode = 'sp_developer_mode';
  static final diagnosticsChanged = ValueNotifier<bool?>(null);
  static const _kNetworkMode = 'sp_network_mode';
  static const _kMtu = 'sp_mtu';
  static const _kBlockUdp443 = 'sp_block_udp443';
  static const _kFailureNotifications = 'sp_failure_notifications';
  static const _kThemeMode = 'sp_theme_mode';
  static const _kLanguageCode = 'sp_language_code';

  // Mirrors autostart/autoConnect into native SharedPreferences so
  // BootReceiver (which runs outside the Flutter engine) can read them
  // without depending on the shared_preferences plugin's internal format.
  static const _nativeChannel = MethodChannel('streampass/settings');

  Future<AppSettings> load() async {
    final prefs = await SharedPreferences.getInstance();
    final raw = prefs.getString(_kExclusions);
    final exclusions = raw != null
        ? List<String>.from(jsonDecode(raw) as List)
        : <String>[];
    final bypassRaw = prefs.getString(_kBypassPackages);
    final bypassPackages = bypassRaw != null
        ? List<String>.from(jsonDecode(bypassRaw) as List)
        : <String>[];
    final developerMode = prefs.getBool(_kDeveloperMode) ?? false;
    final savedMode = prefs.getString(_kNetworkMode) ?? 'split';
    final mode = developerMode || savedMode == 'full_relay' ? savedMode : 'split';
    final savedMtu = prefs.getInt(_kMtu);
    final mtu = developerMode && (savedMtu == 1280 || savedMtu == 1350)
        ? savedMtu!
        : 1400;
    final failureNotifications = prefs.getBool(_kFailureNotifications) ?? true;

    // Keep native prefs in sync for VPN-service reads (BL-051).
    // Do not await — unimplemented channels can hang widget tests on desktop.
    _syncNativeFailureNotifications(failureNotifications);

    return AppSettings(
      autostart: prefs.getBool(_kAutostart) ?? false,
      autoConnect: prefs.getBool(_kAutoConnect) ?? false,
      autoSelectRelay: prefs.getBool(_kAutoRelay) ?? true,
      exclusions: exclusions,
      preferredRegion: prefs.getString(_kPreferredRegion) ?? '',
      preferredServerId: prefs.getString(_kPreferredServer) ?? '',
      bypassPackages: bypassPackages,
      diagnosticsEnabled: prefs.getBool(_kDiagnostics) ?? false,
      developerMode: developerMode,
      networkMode: mode,
      mtu: mtu,
      blockUdp443: developerMode && prefs.getBool(_kBlockUdp443) == true,
      failureNotifications: failureNotifications,
      themeMode: prefs.getString(_kThemeMode) ?? 'dark',
      languageCode: prefs.getString(_kLanguageCode) ?? 'ru',
    );
  }

  Future<void> setAutostart(bool value) async {
    (await SharedPreferences.getInstance()).setBool(_kAutostart, value);
    try {
      await _nativeChannel.invokeMethod('setAutostart', value);
    } on PlatformException {
      // Native channel unavailable in tests / non-Android.
    } on MissingPluginException {
      // ignore
    }
  }

  Future<void> setAutoConnect(bool value) async {
    (await SharedPreferences.getInstance()).setBool(_kAutoConnect, value);
    try {
      await _nativeChannel.invokeMethod('setAutoConnect', value);
    } on PlatformException {
      // ignore
    } on MissingPluginException {
      // ignore
    }
  }

  Future<void> setAutoSelectRelay(bool value) async =>
      (await SharedPreferences.getInstance()).setBool(_kAutoRelay, value);

  Future<void> setPreferredRegion(String code) async =>
      (await SharedPreferences.getInstance()).setString(_kPreferredRegion, code);

  Future<void> setPreferredServerId(String id) async =>
      (await SharedPreferences.getInstance()).setString(_kPreferredServer, id);

  Future<void> setExclusions(List<String> domains) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_kExclusions, jsonEncode(domains));
  }

  Future<void> setBypassPackages(List<String> packages) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_kBypassPackages, jsonEncode(packages));
  }

  Future<void> setDiagnosticsEnabled(bool value) async {
    await (await SharedPreferences.getInstance()).setBool(_kDiagnostics, value);
    diagnosticsChanged.value = value;
  }

  Future<void> setDeveloperMode(bool value) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setBool(_kDeveloperMode, value);
    if (!value) {
      await prefs.remove(_kMtu);
      await prefs.remove(_kBlockUdp443);
      if (prefs.getString(_kNetworkMode) != 'full_relay') {
        await prefs.remove(_kNetworkMode);
      }
    }
  }

  Future<void> setNetworkMode(String mode) async =>
      (await SharedPreferences.getInstance()).setString(_kNetworkMode, mode);

  Future<void> setMtu(int mtu) async =>
      (await SharedPreferences.getInstance()).setInt(_kMtu, mtu);

  Future<void> setBlockUdp443(bool value) async =>
      (await SharedPreferences.getInstance()).setBool(_kBlockUdp443, value);

  Future<void> setFailureNotifications(bool value) async {
    (await SharedPreferences.getInstance()).setBool(_kFailureNotifications, value);
    try {
      await _nativeChannel.invokeMethod('setFailureNotifications', value);
    } on PlatformException {
      // ignore
    } on MissingPluginException {
      // ignore
    }
  }

  Future<void> setThemeMode(String mode) async =>
      (await SharedPreferences.getInstance()).setString(_kThemeMode, mode);

  Future<void> setLanguageCode(String code) async =>
      (await SharedPreferences.getInstance()).setString(_kLanguageCode, code);

  void _syncNativeFailureNotifications(bool value) {
    _nativeChannel.invokeMethod('setFailureNotifications', value).ignore();
  }
}
