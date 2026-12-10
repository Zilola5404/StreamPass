import 'dart:async';
import 'dart:convert';
import 'dart:ui' show ImageFilter;

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../main.dart' show navigateToLogin;
import '../build_info.dart';
import '../services/connection_log.dart';
import '../services/auth_errors.dart';
import '../services/auth_service.dart';
import '../services/rule_engine_service.dart';
import '../services/settings_service.dart';
import '../services/streampass_api.dart';
import '../services/api_timeouts.dart';
import '../services/user_facing_errors.dart';
import '../services/vpn_channel.dart';
import '../services/connection_controller.dart';
import '../services/client_update.dart';
import '../services/diag_uploader.dart';
import '../services/connection_duration.dart';
import '../services/relay_picker.dart';
import '../services/session_stats.dart';
import '../theme/app_theme.dart';
import '../layout/adaptive.dart';
import '../widgets/connect_orb.dart';
import 'settings_screen.dart';
import 'subscription_screen.dart';
import 'servers_screen.dart';
import 'package:url_launcher/url_launcher.dart';

class HomeScreen extends StatefulWidget {
  final StreamPassApi api;
  final AuthService authService;
  final void Function(int tabIndex)? onNavigateTab;

  const HomeScreen({
    super.key,
    required this.api,
    required this.authService,
    this.onNavigateTab,
  });

  @override
  State<HomeScreen> createState() => HomeScreenState();
}

class HomeScreenState extends State<HomeScreen> with AutomaticKeepAliveClientMixin {
  ConnState _state = ConnState.disconnected;
  RelayServer? _selectedRelay;
  int? _pingMs;
  String? _errorMessage;
  bool _autoMode = true;
  bool _loadingRelay = true;
  SubscriptionInfo? _subscription;
  bool _loadingSubscription = true;
  bool _subscriptionCheckFailed = false;
  StreamSubscription<VpnStatusUpdate>? _sub;
  final _connectLog = ConnectionLog.instance;
  late final RuleEngineService _ruleEngine = RuleEngineService(api: widget.api);
  int _pendingRulesVersion = 0;
  /// Cursor for partial online-stats flush (not the UI session clock).
  DateTime? _statsAccruedUntil;
  Timer? _durationTimer;
  Timer? _healthTimer;
  String _durationLabel = 'Smart routing';
  final _sessionStats = SessionStatsService();
  bool _failoverInFlight = false;
  DiagUploader? _diagUploader;
  Timer? _statsFlushTimer;
  /// RELEASE-NETWORK-001: tear down if first_byte never arrives (Android).
  Timer? _androidTrafficWatchdog;
  /// Issue #4: autoConnect must not loop forever when server is offline.
  int _autoConnectFailures = 0;
  static const _maxAutoConnectFailures = 2;

  @override
  bool get wantKeepAlive => true;

  /// Called when returning to the home tab (relay card refresh).
  Future<void> refreshRelayDisplay() async {
    await _loadStartupData(allowAutoConnect: false);
  }

  @override
  void initState() {
    super.initState();
    _sub = VpnChannel.statusStream.listen(_onStatus);
    ConnectionController.instance.addListener(_onGlobalConnection);
    SettingsService.diagnosticsChanged.addListener(_onDiagnosticsChanged);
    _bootstrapDiagUploader();
    _bootstrap();
  }

  Future<void> _bootstrapDiagUploader() async {
    final settings = await SettingsService().load();
    if (!mounted) return;
    _setDiagnosticsEnabled(
      SettingsService.diagnosticsChanged.value ?? settings.diagnosticsEnabled,
    );
  }

  void _onDiagnosticsChanged() =>
      _setDiagnosticsEnabled(SettingsService.diagnosticsChanged.value == true);

  void _setDiagnosticsEnabled(bool enabled) {
    if (enabled) {
      _diagUploader ??= DiagUploader(api: widget.api)..start();
    } else {
      _diagUploader?.stop();
      _diagUploader = null;
    }
  }

  Future<void> _bootstrap() async {
    await _checkClientUpdate();
    await _loadSubscription();
    await _loadStartupData();
    await _enforceEntitlement();
    await _restoreVpnState();
  }

  /// Disconnect tunnel when subscription expired or no healthy relay is available.
  Future<void> _enforceEntitlement() async {
    final entitled = _subscription?.isActive == true;
    final relay = _selectedRelay;
    final relayOk = relay != null &&
        relay.healthy &&
        relay.connectionConfig.isNotEmpty;
    if (entitled && relayOk) return;

    try {
      final native = await VpnChannel.fetchNativeStatus();
      final tunnelUp = native?.event == VpnEvent.connected ||
          native?.event == VpnEvent.connecting;
      if (!tunnelUp && _state != ConnState.connected && _state != ConnState.connecting) {
        return;
      }
    } catch (_) {}

    _connectLog.warn('connect', 'entitlement disconnect', {
      'subscription': '${_subscription?.isActive ?? false}',
      'relay': relay?.id ?? 'none',
      'relayHealthy': '${relay?.healthy ?? false}',
    });
    try {
      await VpnChannel.disconnect();
    } catch (_) {}
    if (!mounted) return;
    setState(() {
      _state = ConnState.disconnected;
      _stopDurationTimer();
      if (!entitled) {
        _errorMessage = null;
      } else if (!relayOk) {
        _errorMessage = UserFacingErrors.serverUnavailable;
        _selectedRelay = null;
      }
    });
  }

  /// Refreshes subscription + server catalog before connect; returns false when blocked.
  Future<bool> _refreshConnectPrerequisites() async {
    try {
      late SubscriptionInfo info;
      late List<RelayServer> servers;
      late AppSettings settings;
      await Future.wait<void>([
        widget.api.fetchSubscription().then<void>((value) => info = value),
        widget.api.fetchServers().then<void>((value) => servers = value),
        SettingsService().load().then<void>((value) => settings = value),
      ]);
      final selected = pickBestRelay(
        servers,
        preferredRegion: settings.preferredRegion,
        preferredServerId: settings.preferredServerId,
        autoSelect: settings.autoSelectRelay,
      );
      if (!mounted) return false;
      setState(() {
        _subscription = info;
        _loadingSubscription = false;
        _selectedRelay = selected;
        _loadingRelay = false;
        _pingMs = selected?.rttMs;
        _subscriptionCheckFailed = false;
      });
      _connectLog.info('api', 'connect prerequisites', {
        'subscription': '${info.isActive}',
        'healthyRelays': '${connectableRelays(servers).length}',
        'selected': selected?.id ?? 'none',
      });
      if (!info.isActive) return false;
      if (selected == null) return false;
      return true;
    } on SessionExpiredException {
      if (mounted) {
        navigateToLogin(context, widget.authService, widget.api);
      }
      return false;
    } catch (e) {
      if (!mounted) return false;
      _connectLog.error('connect', 'prerequisites refresh failed', {'error': '$e'});
      final mapped = UserFacingErrors.map(e, fallback: UserFacingErrors.serverUnavailable);
      setState(() {
        _subscriptionCheckFailed = UserFacingErrors.isNetworkOrServer(e);
        _errorMessage = mapped;
        _state = ConnState.error;
      });
      return false;
    }
  }

  Future<void> _restoreVpnState() async {
    try {
      if (_subscription?.isActive != true || _selectedRelay == null) {
        return;
      }
      final native = await VpnChannel.fetchNativeStatus();
      if (!mounted || native == null) return;
      if (native.event != VpnEvent.connected) return;
      if (!ConnectionController.instance.showConnected) return;
      setState(() {
        _state = ConnState.connected;
        _pingMs = _effectivePing(native.pingMs);
      });
      _beginConnectedSession();
      unawaited(_ruleEngine.start(initialVersion: _pendingRulesVersion));
    } catch (_) {
      // Non-fatal — UI stays on disconnected until user connects.
    }
  }

  Future<void> _checkClientUpdate() async {
    try {
      final cfg = await widget.api.fetchConfig();
      final result = evaluateClientUpdate(
        currentVersion: BuildInfo.version,
        minSupportedVersion: cfg.minSupportedClientVersion,
        latestVersion: cfg.latestClientVersion,
        downloadUrl: cfg.clientDownloadUrl,
      );
      if (!mounted || !result.hasUpdate) return;
      _connectLog.info('update', 'client update check', {
        'urgency': result.urgency.name,
        'current': result.currentVersion,
        'latest': result.latestVersion ?? '',
        'min': result.minSupportedVersion ?? '',
      });
      await _showUpdateDialog(result);
    } catch (e) {
      _connectLog.warn('update', 'config fetch for update check failed', {'error': '$e'});
    }
  }

  Future<void> _showUpdateDialog(UpdateCheckResult result) async {
    final required = result.urgency == UpdateUrgency.required;
    final url = result.downloadUrl;
    await showDialog<void>(
      context: context,
      barrierDismissible: !required,
      builder: (ctx) => AlertDialog(
        title: Text(required ? 'Требуется обновление' : 'Доступно обновление'),
        content: Text(
          required
              ? 'Эта версия клиента (${result.currentVersion}) больше не поддерживается. '
                  'Минимум: ${result.minSupportedVersion ?? "—"}. '
                  'Установите новую версию, чтобы продолжить.'
              : 'Доступна версия ${result.latestVersion}. Сейчас установлена ${result.currentVersion}.',
        ),
        actions: [
          if (!required)
            TextButton(
              onPressed: () => Navigator.of(ctx).pop(),
              child: const Text('Позже'),
            ),
          if (url != null && url.isNotEmpty)
            FilledButton(
              onPressed: () async {
                final uri = Uri.tryParse(url);
                if (uri != null) {
                  await launchUrl(uri, mode: LaunchMode.externalApplication);
                }
                if (!required && ctx.mounted) Navigator.of(ctx).pop();
              },
              child: const Text('Скачать'),
            )
          else if (required)
            TextButton(
              onPressed: () => Navigator.of(ctx).pop(),
              child: const Text('Понятно'),
            ),
        ],
      ),
    );
  }

  Future<void> _loadSubscription() async {
    try {
      final info = await widget.api.fetchSubscription();
      if (!mounted) return;
      setState(() {
        _subscription = info;
        _loadingSubscription = false;
      });
      _connectLog.info('api', 'subscription loaded', {'active': '${info.isActive}'});
    } on SessionExpiredException {
      _connectLog.error('auth', 'subscription fetch: session expired');
      if (!mounted) return;
      navigateToLogin(context, widget.authService, widget.api);
    } catch (e) {
      if (!mounted) return;
      _connectLog.error('api', 'subscription fetch failed', {'error': '$e'});
      setState(() {
        _subscriptionCheckFailed = UserFacingErrors.isNetworkOrServer(e);
        _subscription = _subscriptionCheckFailed
            ? null
            : const SubscriptionInfo(isActive: false);
        _loadingSubscription = false;
      });
    }
  }

  Future<void> _openSubscriptionScreen() async {
    await Navigator.of(context).push(
      MaterialPageRoute(builder: (_) => SubscriptionScreen(api: widget.api)),
    );
    _loadSubscription();
  }

  Future<void> _loadStartupData({bool allowAutoConnect = true}) async {
    try {
      final settings = await SettingsService().load();
      final servers = await widget.api.fetchServers();
      final selected = pickBestRelay(
        servers,
        preferredRegion: settings.preferredRegion,
        preferredServerId: settings.preferredServerId,
        autoSelect: settings.autoSelectRelay,
      );
      if (!mounted) return;
      setState(() {
        _selectedRelay = selected;
        _pingMs = _selectedRelay?.rttMs;
        _loadingRelay = false;
        _autoMode = settings.autoSelectRelay;
      });
      _connectLog.info('api', 'servers loaded', {
        'count': '${servers.length}',
        'selected': _selectedRelay?.id ?? 'none',
        'region': _selectedRelay?.region ?? '',
      });
      if (allowAutoConnect) {
        await _maybeAutoConnect();
      }
    } on SessionExpiredException {
      _connectLog.error('auth', 'fetchServers: session expired');
      if (!mounted) return;
      navigateToLogin(context, widget.authService, widget.api);
    } catch (e) {
      if (!mounted) return;
      _connectLog.error('api', 'fetchServers failed', {'error': '$e'});
      final network = UserFacingErrors.isNetworkOrServer(e);
      setState(() {
        _loadingRelay = false;
        if (network) {
          _subscriptionCheckFailed = true;
          _errorMessage = null;
          _state = ConnState.disconnected;
        } else {
          _errorMessage = UserFacingErrors.map(
            e,
            fallback: UserFacingErrors.serverUnavailable,
          );
          _state = ConnState.error;
        }
      });
    }
  }

  Future<void> _openServersPicker() async {
    if (widget.onNavigateTab != null) {
      widget.onNavigateTab!(2);
      return;
    }
    final wasConnected = _state == ConnState.connected;
    final result = await Navigator.of(context).push<RelayPickResult>(
      MaterialPageRoute(
        builder: (_) => ServersScreen(
          api: widget.api,
          authService: widget.authService,
          selectedServerId: _selectedRelay?.id,
        ),
      ),
    );
    if (!mounted) return;
    if (result == null) return;

    if (wasConnected) {
      _connectLog.info('connect', 'reconnect after server change');
      try {
        await VpnChannel.disconnect();
      } catch (_) {}
      if (mounted) {
        _stopDurationTimer();
        setState(() {
          _state = ConnState.disconnected;
        });
      }
      unawaited(_sessionStats.recordReconnect());
    }

    setState(() => _loadingRelay = true);
    await _loadStartupData(allowAutoConnect: !wasConnected);

    if (wasConnected &&
        mounted &&
        _subscription?.isActive == true &&
        _selectedRelay != null &&
        _state == ConnState.disconnected) {
      await _toggleConnection();
    }
  }

  Future<void> _setAutoMode(bool value) async {
    setState(() => _autoMode = value);
    await SettingsService().setAutoSelectRelay(value);
    if (value) {
      await SettingsService().setPreferredServerId('');
    }
    if (!mounted) return;
    setState(() => _loadingRelay = true);
    final wasConnected = _state == ConnState.connected;
    if (wasConnected) {
      try {
        await VpnChannel.disconnect();
      } catch (_) {}
      if (mounted) {
        setState(() {
          _state = ConnState.disconnected;
          _stopDurationTimer();
        });
      }
    }
    await _loadStartupData(allowAutoConnect: !wasConnected);
    if (wasConnected &&
        mounted &&
        _subscription?.isActive == true &&
        _selectedRelay != null &&
        _state == ConnState.disconnected) {
      await _toggleConnection();
    }
  }

  Future<void> _maybeAutoConnect() async {
    if (_subscription?.isActive != true) return;
    if (_autoConnectFailures >= _maxAutoConnectFailures) {
      _connectLog.warn('connect', 'autoConnect stopped after failures', {
        'failures': '$_autoConnectFailures',
      });
      return;
    }
    final settings = await SettingsService().load();
    if (settings.autoConnect && _state == ConnState.disconnected) {
      await _toggleConnection(fromAuto: true);
    }
  }

  void _noteAutoConnectFailure({bool fromAuto = false}) {
    if (!fromAuto) return;
    _autoConnectFailures++;
    _connectLog.warn('connect', 'autoConnect failure counted', {
      'failures': '$_autoConnectFailures',
    });
  }

  void _resetAutoConnectFailures() {
    _autoConnectFailures = 0;
  }

  @override
  void dispose() {
    SettingsService.diagnosticsChanged.removeListener(_onDiagnosticsChanged);
    _diagUploader?.stop();
    _durationTimer?.cancel();
    _statsFlushTimer?.cancel();
    _healthTimer?.cancel();
    _androidTrafficWatchdog?.cancel();
    _ruleEngine.stop();
    _sub?.cancel();
    ConnectionController.instance.removeListener(_onGlobalConnection);
    super.dispose();
  }

  void _armAndroidTrafficWatchdog() {
    _androidTrafficWatchdog?.cancel();
    if (kIsWeb || defaultTargetPlatform != TargetPlatform.android) return;
    _androidTrafficWatchdog = Timer(ApiTimeouts.trafficReady, () {
      if (!mounted) return;
      final c = ConnectionController.instance;
      if (c.trafficReady) return;
      if (c.event != VpnEvent.connected && c.event != VpnEvent.connecting) {
        return;
      }
      _connectLog.warn('vpn', 'traffic_ready timeout — tearing down');
      setState(() {
        _state = ConnState.error;
        _errorMessage = UserFacingErrors.connectFailed;
      });
      unawaited(_safeDisconnectAfterError());
    });
  }

  void _cancelAndroidTrafficWatchdog() {
    _androidTrafficWatchdog?.cancel();
    _androidTrafficWatchdog = null;
  }

  void _startDurationTimer() {
    _durationTimer?.cancel();
    _durationTimer = Timer.periodic(const Duration(seconds: 1), (_) {
      if (!mounted) return;
      final c = ConnectionController.instance;
      if (!c.showConnected) return;
      setState(() {
        _durationLabel = formatConnectionDuration(c.liveSessionDuration);
      });
    });
    _startStatsFlushTimer();
    _startHealthPoll();
  }

  void _startStatsFlushTimer() {
    _statsFlushTimer?.cancel();
    _statsFlushTimer = Timer.periodic(const Duration(seconds: 30), (_) {
      _flushPartialOnlineStats();
    });
  }

  void _flushPartialOnlineStats() {
    final sessionStart = ConnectionController.instance.sessionStartedAt;
    if (sessionStart == null || _state != ConnState.connected) return;
    final from = _statsAccruedUntil ?? sessionStart;
    final now = DateTime.now();
    final sec = now.difference(from).inSeconds;
    if (sec <= 0) return;
    unawaited(_sessionStats.addOnlineSeconds(sec));
    _statsAccruedUntil = now;
    final ping = _pingMs;
    if (ping != null && ping > 0) {
      unawaited(_sessionStats.recordRtt(ping));
    }
  }

  void _stopDurationTimer() {
    final sessionStart = ConnectionController.instance.sessionStartedAt;
    // Prefer local accrued cursor; session clock may already be cleared on disconnect.
    final from = _statsAccruedUntil ?? sessionStart;
    if (from != null) {
      final sec = DateTime.now().difference(from).inSeconds;
      if (sec > 0) {
        unawaited(_sessionStats.addOnlineSeconds(sec));
      }
    }
    _durationTimer?.cancel();
    _durationTimer = null;
    _statsAccruedUntil = null;
    _durationLabel = 'Smart routing';
    _statsFlushTimer?.cancel();
    _statsFlushTimer = null;
    _stopHealthPoll();
  }

  /// Arms UI timers once per user-visible connected session (shared clock).
  void _beginConnectedSession() {
    final c = ConnectionController.instance;
    if (!c.showConnected) return;
    final since = c.sessionStartedAt;
    if (since == null) return;
    final first = _durationTimer == null;
    _statsAccruedUntil ??= since;
    if (first) {
      _durationLabel = formatConnectionDuration(c.liveSessionDuration);
      _startDurationTimer();
    }
  }

  void _startHealthPoll() {
    _healthTimer?.cancel();
    _healthTimer = Timer.periodic(const Duration(seconds: 10), (_) {
      unawaited(_checkRelayHealth());
    });
  }

  void _stopHealthPoll() {
    _healthTimer?.cancel();
    _healthTimer = null;
  }

  Future<void> _checkRelayHealth() async {
    if (!mounted ||
        _state != ConnState.connected ||
        !_autoMode ||
        _failoverInFlight) {
      return;
    }
    try {
      final settings = await SettingsService().load();
      if (!settings.autoSelectRelay) return;
      final servers = await widget.api.fetchServers();
      final best = pickBestRelay(
        servers,
        preferredRegion: settings.preferredRegion,
        autoSelect: true,
      );
      if (!shouldFailoverRelay(
        current: _selectedRelay,
        servers: servers,
        best: best,
        autoSelect: true,
      )) {
        return;
      }
      await _failoverTo(best!);
    } catch (e) {
      _connectLog.warn('connect', 'relay health check failed', {'error': '$e'});
    }
  }

  Future<void> _failoverTo(RelayServer next, {String reason = 'degraded'}) async {
    if (_failoverInFlight) return;
    _failoverInFlight = true;
    try {
      _connectLog.info('connect', 'auto failover', {
        'from': _selectedRelay?.id ?? '',
        'to': next.id,
        'reason': reason,
      });
      try {
        await VpnChannel.disconnect();
      } catch (_) {}
      if (!mounted) return;
      _stopDurationTimer();
      setState(() {
        _selectedRelay = next;
        _pingMs = next.rttMs > 0 ? next.rttMs : _pingMs;
        _state = ConnState.disconnected;
      });
      unawaited(_sessionStats.recordReconnect());
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(
            content: Text('Переключили сервер для стабильности'),
            duration: Duration(seconds: 3),
          ),
        );
      }
      if (mounted &&
          _subscription?.isActive == true &&
          _state == ConnState.disconnected) {
        await _toggleConnection();
      }
    } finally {
      _failoverInFlight = false;
    }
  }

  int? _effectivePing(int? nativePing) {
    if (nativePing != null && nativePing > 0) return nativePing;
    final relayPing = _selectedRelay?.rttMs;
    if (relayPing != null && relayPing > 0) return relayPing;
    return null;
  }

  void _onGlobalConnection() {
    final c = ConnectionController.instance;
    // Stage 6: traffic_ready may arrive after VpnEvent.connected — flip UI then.
    if (c.showConnected && _state == ConnState.connecting) {
      if (c.trafficReady) {
        _connectLog.info('connect', 'release traffic ready');
      }
      _cancelAndroidTrafficWatchdog();
      setState(() {
        _state = ConnState.connected;
        _errorMessage = null;
      });
      _resetAutoConnectFailures();
      _beginConnectedSession();
      return;
    }
    _onStatus(c.status);
  }

  void _onStatus(VpnStatusUpdate update) {
    if (!mounted) return;

    try {
      if (update.event == VpnEvent.connected) {
        unawaited(_ruleEngine.start(initialVersion: _pendingRulesVersion));
      } else if (update.event == VpnEvent.disconnected) {
        _ruleEngine.stop();
      }
    } catch (_) {
      // Rule engine must never crash the UI / process.
    }

    if (!mounted) return;
    setState(() {
      switch (update.event) {
        case VpnEvent.connecting:
          // Ignore transient connecting while already user-visible connected
          // (e.g. async relay attach must not reset the session timer).
          if (_state == ConnState.connected &&
              ConnectionController.instance.showConnected) {
            break;
          }
          if (_state == ConnState.disconnecting) break;
          _state = ConnState.connecting;
          _stopDurationTimer();
        case VpnEvent.connected:
          if (!ConnectionController.instance.showConnected) {
            _state = ConnState.connecting;
          } else {
            _cancelAndroidTrafficWatchdog();
            _state = ConnState.connected;
            _errorMessage = null;
            _resetAutoConnectFailures();
            _pingMs = _effectivePing(update.pingMs);
            final ping = _pingMs;
            if (ping != null && ping > 0) {
              unawaited(_sessionStats.recordRtt(ping));
            }
          }
        case VpnEvent.disconnected:
          _cancelAndroidTrafficWatchdog();
          if (_state == ConnState.disconnecting) {
            _state = ConnState.disconnected;
          } else if (_state != ConnState.error) {
            _state = ConnState.disconnected;
          }
          _stopDurationTimer();
          _pingMs = _effectivePing(_selectedRelay?.rttMs);
        case VpnEvent.permissionDenied:
          _cancelAndroidTrafficWatchdog();
          _state = ConnState.error;
          _stopDurationTimer();
          _errorMessage = UserFacingErrors.permissionDenied;
        case VpnEvent.error:
          _cancelAndroidTrafficWatchdog();
          _state = ConnState.error;
          _stopDurationTimer();
          final raw = update.errorMessage ?? '';
          if (AuthErrorCodes.isExpiredMessage(raw)) {
            _errorMessage = UserFacingErrors.sessionExpired;
            navigateToLogin(context, widget.authService, widget.api);
          } else {
            _errorMessage = UserFacingErrors.map(
              raw,
              fallback: UserFacingErrors.connectFailed,
            );
            // Tear down any half-open tunnel (esp. Windows async relay fail).
            unawaited(_safeDisconnectAfterError());
            if (_autoMode &&
                !UserFacingErrors.isServerUnavailableMessage(_errorMessage)) {
              unawaited(_tryFailoverAfterError());
            }
          }
      }
    });
    if (update.event == VpnEvent.connected &&
        ConnectionController.instance.showConnected) {
      _beginConnectedSession();
    }
  }

  Future<void> _safeDisconnectAfterError() async {
    try {
      await VpnChannel.disconnect();
    } catch (_) {}
  }

  Future<void> _tryFailoverAfterError() async {
    if (_failoverInFlight || !_autoMode) return;
    if (_autoConnectFailures >= _maxAutoConnectFailures) return;
    if (UserFacingErrors.isServerUnavailableMessage(_errorMessage)) return;
    try {
      final settings = await SettingsService().load();
      if (!settings.autoSelectRelay) return;
      final servers = await widget.api.fetchServers();
      final others = connectableRelays(servers)
          .where((s) => s.id != _selectedRelay?.id)
          .toList();
      final best = pickBestRelay(
        others,
        preferredRegion: settings.preferredRegion,
        autoSelect: true,
      );
      if (best != null && best.healthy) {
        await _failoverTo(best, reason: 'error');
      }
    } catch (_) {}
  }

  Future<void> _toggleConnection({bool fromAuto = false}) async {
    if (_state == ConnState.disconnecting) return;

    if (_state == ConnState.connected || _state == ConnState.connecting) {
      setState(() {
        _state = ConnState.disconnecting;
        _stopDurationTimer();
      });
      try {
        await VpnChannel.disconnect();
      } catch (_) {}
      if (mounted) {
        setState(() => _state = ConnState.disconnected);
      }
      return;
    }

    // Manual retry clears autoConnect budget.
    if (!fromAuto) {
      _resetAutoConnectFailures();
    }

    setState(() {
      _state = ConnState.connecting;
      _errorMessage = null;
    });
    final allowed = await _refreshConnectPrerequisites();
    if (!allowed) {
      if (_subscription?.isActive != true && !_subscriptionCheckFailed) {
        _connectLog.warn('connect', 'blocked: subscription inactive');
        if (mounted) {
          setState(() => _state = ConnState.disconnected);
          ScaffoldMessenger.of(context).showSnackBar(
            const SnackBar(
              content: Text('Пробный период закончился. Выберите тариф.'),
              duration: Duration(seconds: 3),
            ),
          );
        }
        await _openSubscriptionScreen();
      } else {
        _connectLog.warn('connect', 'blocked: no healthy servers / api');
        if (mounted) {
          setState(() {
            _state = ConnState.error;
            _errorMessage ??= UserFacingErrors.serverUnavailable;
          });
        }
        _noteAutoConnectFailure(fromAuto: fromAuto);
      }
      if (mounted && _state == ConnState.connecting) {
        setState(() => _state = ConnState.disconnected);
      }
      return;
    }

    final relay = _selectedRelay!;
    _connectLog.beginConnectSession(relayId: relay.id, host: relay.host);
    _connectLog.info('app', 'build ${BuildInfo.label}');
    setState(() {
      _errorMessage = null;
      _state = ConnState.connecting;
    });
    try {
      var rulesJson = '';
      var exclusionsJson = '[]';
      var bypassPackagesJson = '[]';
      var networkMode = 'split';
      var mtu = 1400;
      var blockUdp443 = false;
      var optionsJson = '';
      try {
        final settings = await SettingsService().load();
        exclusionsJson = jsonEncode(settings.exclusions);
        bypassPackagesJson = jsonEncode(settings.bypassPackages);
        // Default product path is split (docs/07.4 §9). Diagnostics may set
        // full_relay / direct_test / tcp_only — honor it so QA can A/B modes.
        networkMode = settings.networkMode;
        if (networkMode != 'split' &&
            networkMode != 'full_relay' &&
            networkMode != 'direct_test' &&
            networkMode != 'tcp_only') {
          networkMode = 'split';
        }
        mtu = settings.mtu;
        blockUdp443 = settings.blockUdp443 || networkMode == 'tcp_only';
        optionsJson = jsonEncode({
          'networkMode': networkMode,
          'mtu': mtu,
          'blockUdp443': blockUdp443,
        });
        if (networkMode == 'direct_test' || networkMode == 'tcp_only') {
          _connectLog.warn('vpn',
              'diagnostic networkMode=$networkMode');
        }
        final ruleSet = await widget.api.fetchRules().timeout(ApiTimeouts.http);
        rulesJson = jsonEncode(ruleSet.toJson());
        _pendingRulesVersion = ruleSet.version;
        _connectLog.info('decision', 'rules loaded', {
          'version': '${ruleSet.version}',
          'count': '${ruleSet.rules.length}',
          'exclusions': '${settings.exclusions.length}',
          'bypassApps': '${settings.bypassPackages.length}',
          'networkMode': networkMode,
          'mtu': '$mtu',
        });
      } catch (e) {
        _connectLog.warn('decision', 'rules load failed, using defaults', {'error': '$e'});
      }
      final accepted = await VpnChannel.connect(
        relay,
        rulesJson: rulesJson,
        exclusionsJson: exclusionsJson,
        bypassPackagesJson: bypassPackagesJson,
        networkMode: networkMode,
        mtu: mtu,
        blockUdp443: blockUdp443,
        optionsJson: optionsJson,
      );
      if (!accepted && mounted) {
        setState(() {
          _state = ConnState.error;
          _errorMessage = UserFacingErrors.connectFailed;
        });
        _noteAutoConnectFailure(fromAuto: fromAuto);
      } else if (accepted) {
        // accepted=true: statusStream drives connected / traffic_ready.
        _armAndroidTrafficWatchdog();
      }
    } on VpnConnectException catch (e) {
      _connectLog.error('connect', 'VpnConnectException', {'message': e.message});
      if (!mounted) return;
      setState(() {
        _state = ConnState.error;
        _errorMessage = UserFacingErrors.map(
          e.message,
          fallback: UserFacingErrors.connectFailed,
        );
      });
      _noteAutoConnectFailure(fromAuto: fromAuto);
      unawaited(_safeDisconnectAfterError());
    } catch (e) {
      // TimeoutException / unexpected — never leave UI stuck in connecting.
      _connectLog.error('connect', 'connect failed', {'error': '$e'});
      if (!mounted) return;
      setState(() {
        _state = ConnState.error;
        _errorMessage = UserFacingErrors.map(
          e,
          fallback: UserFacingErrors.connectFailed,
        );
      });
      _noteAutoConnectFailure(fromAuto: fromAuto);
      unawaited(_safeDisconnectAfterError());
    }
  }

  @override
  Widget build(BuildContext context) {
    super.build(context);
    final statusText = switch (_state) {
      ConnState.connected => UserFacingErrors.connected,
      ConnState.connecting => UserFacingErrors.connecting,
      ConnState.disconnecting => UserFacingErrors.disconnecting,
      ConnState.disconnected => 'Ускорение выключено',
      ConnState.error =>
        _errorMessage ?? UserFacingErrors.connectFailed,
    };

    return Stack(
      children: [
        _AmbientBackground(state: _state),
        SafeArea(
            child: Column(
              children: [
                _TopBar(
                  showMenu: !isWideLayout(context),
                  onSettings: () {
                    if (widget.onNavigateTab != null) {
                      widget.onNavigateTab!(3);
                    } else {
                      Navigator.of(context).push(
                        MaterialPageRoute(
                          builder: (_) => SettingsScreen(
                            api: widget.api,
                            authService: widget.authService,
                          ),
                        ),
                      );
                    }
                  },
                  onSubscription: _openSubscriptionScreen,
                  subscriptionActive: _subscription?.isActive ?? false,
                ),
                Expanded(
                  child: LayoutBuilder(
                    builder: (context, constraints) {
                      final wide = isWideLayout(context);
                      final width = wide
                          ? constraints.maxWidth.clamp(0, 980).toDouble()
                          : constraints.maxWidth;
                      return Align(
                        alignment: Alignment.topCenter,
                        child: SizedBox(
                          width: width,
                          height: constraints.maxHeight,
                          child: ListView(
                    padding: const EdgeInsets.fromLTRB(22, 8, 22, 24),
                    children: [
                      ConnectOrb(
                        state: _state,
                        label: statusText,
                        subtitle: _state == ConnState.connected ? _durationLabel : '',
                        onTap: _toggleConnection,
                      ),
                      const SizedBox(height: 24),
                      if (!_loadingSubscription && _subscriptionCheckFailed) ...[
                        _BackendUnreachableBanner(onRetry: () {
                          setState(() {
                            _loadingSubscription = true;
                            _loadingRelay = true;
                            _subscriptionCheckFailed = false;
                            _errorMessage = null;
                            _state = ConnState.disconnected;
                          });
                          _bootstrap();
                        }),
                        const SizedBox(height: 14),
                      ] else if (!_loadingSubscription &&
                          _subscription?.isTrial == true &&
                          _subscription?.isActive == true) ...[
                        _TrialBanner(
                          daysLeft: _subscription!.daysLeft,
                          onTap: _openSubscriptionScreen,
                        ),
                        const SizedBox(height: 14),
                      ] else if (!_loadingSubscription && _subscription?.isActive != true) ...[
                        _PaywallBanner(onTap: _openSubscriptionScreen),
                        const SizedBox(height: 14),
                      ],
                      _RelayCard(
                        relay: _selectedRelay,
                        pingMs: _pingMs,
                        loading: _loadingRelay,
                        onTap: _openServersPicker,
                      ),
                      const SizedBox(height: 14),
                      _RouteCard(
                        autoMode: _autoMode,
                        onAutoModeChanged: _setAutoMode,
                      ),
                    ],
                          ),
                        ),
                      );
                    },
                  ),
                ),
              ],
            ),
        ),
      ],
    );
  }
}

class _TopBar extends StatelessWidget {
  final VoidCallback onSettings;
  final VoidCallback onSubscription;
  final bool subscriptionActive;
  final bool showMenu;

  const _TopBar({
    required this.onSettings,
    required this.onSubscription,
    required this.subscriptionActive,
    this.showMenu = true,
  });

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(18, 10, 18, 8),
      child: Row(
        children: [
          if (showMenu)
            IconButton(
              onPressed: onSettings,
              icon: const Icon(Icons.menu_rounded),
            )
          else
            const SizedBox(width: 48),
          Expanded(
            child: Center(
              child: Semantics(
                image: true,
                label: 'StreamPass',
                child: ExcludeSemantics(
                  child: FittedBox(
                    fit: BoxFit.scaleDown,
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        const _HeaderArrow(),
                        const SizedBox(width: 5),
                        ClipRect(
                          child: Align(
                            alignment: Alignment.centerRight,
                            widthFactor: .72,
                            child: Image.asset('assets/razgon/header.png', width: 150, height: 33),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
          IconButton(
            onPressed: onSubscription,
            icon: Icon(
              Icons.workspace_premium_rounded,
              color: subscriptionActive ? AppColors.amber : AppColors.textSecondary,
            ),
          ),
        ],
      ),
    );
  }
}


class _HeaderArrow extends StatefulWidget {
  const _HeaderArrow();

  @override
  State<_HeaderArrow> createState() => _HeaderArrowState();
}

class _HeaderArrowState extends State<_HeaderArrow>
    with SingleTickerProviderStateMixin {
  late final _light = AnimationController(
    vsync: this,
    duration: const Duration(seconds: 5),
  );

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (MediaQuery.disableAnimationsOf(context) || !TickerMode.of(context)) {
      _light.stop();
      _light.value = 0;
    } else if (!_light.isAnimating) {
      _light.repeat();
    }
  }

  @override
  void dispose() {
    _light.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return RepaintBoundary(
      child: AnimatedBuilder(
        animation: _light,
        child: ShaderMask(
          blendMode: BlendMode.srcIn,
          shaderCallback: (bounds) => const LinearGradient(
            begin: Alignment(-.35, -1),
            end: Alignment(.35, 1),
            colors: [Color(0xFFFFAA56), Color(0xFFFF6B13), Color(0xFFC53604)],
            stops: [0, .43, 1],
          ).createShader(bounds),
          child: Image.asset('assets/razgon/flat.png', width: 38, height: 33),
        ),
        builder: (context, child) {
          final progress = ((_light.value - .30) / .50).clamp(0.0, 1.0);
          final sweep = Curves.easeInOutCubic.transform(progress);
          final x = -2 + 4 * sweep;
          return ShaderMask(
            blendMode: BlendMode.srcATop,
            shaderCallback: (bounds) => LinearGradient(
              begin: Alignment(x - .32, -.12),
              end: Alignment(x + .32, .12),
              colors: const [
                Color(0x00FFF2D9),
                Color(0xBBFFE2B4),
                Color(0x00FFF2D9),
              ],
            ).createShader(bounds),
            child: child,
          );
        },
      ),
    );
  }
}

class _BackendUnreachableBanner extends StatelessWidget {
  final VoidCallback onRetry;
  const _BackendUnreachableBanner({required this.onRetry});

  @override
  Widget build(BuildContext context) {
    return _GlassCard(
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          const Icon(Icons.cloud_off_rounded, color: AppColors.danger),
          const SizedBox(width: 14),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(UserFacingErrors.serverUnavailable,
                    style: Theme.of(context).textTheme.titleMedium),
                const SizedBox(height: 4),
                Text(
                  'Не удалось загрузить серверы и подписку. '
                  'Проверьте интернет и нажмите «Повторить».',
                  style: Theme.of(context).textTheme.bodySmall,
                ),
                const SizedBox(height: 10),
                TextButton(onPressed: onRetry, child: const Text('Повторить')),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _TrialBanner extends StatelessWidget {
  final int daysLeft;
  final VoidCallback onTap;
  const _TrialBanner({required this.daysLeft, required this.onTap});

  @override
  Widget build(BuildContext context) {
    final label = daysLeft <= 0
        ? 'Пробный период заканчивается сегодня'
        : daysLeft == 1
            ? 'Пробный период: остался 1 день'
            : 'Пробный период: осталось $daysLeft дн.';
    return GestureDetector(
      onTap: onTap,
      child: _GlassCard(
        child: Row(
          children: [
            const Icon(Icons.timer_outlined, color: AppColors.accent),
            const SizedBox(width: 14),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(label, style: Theme.of(context).textTheme.titleMedium),
                  const SizedBox(height: 4),
                  Text(
                    'Тарифы загружаются с сервера — выберите заранее',
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                ],
              ),
            ),
            const Icon(Icons.chevron_right_rounded, color: AppColors.textSecondary),
          ],
        ),
      ),
    );
  }
}

class _PaywallBanner extends StatelessWidget {
  final VoidCallback onTap;
  const _PaywallBanner({required this.onTap});

  @override
  Widget build(BuildContext context) {
    return GestureDetector(
      onTap: onTap,
      child: _GlassCard(
        child: Row(
          children: [
            const Icon(Icons.workspace_premium_rounded, color: AppColors.amber),
            const SizedBox(width: 14),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('Пробный период закончился',
                      style: Theme.of(context).textTheme.titleMedium),
                  const SizedBox(height: 4),
                  Text(
                    'Выберите тариф, чтобы продолжить пользоваться StreamPass.',
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                ],
              ),
            ),
            const Icon(Icons.chevron_right_rounded, color: AppColors.textSecondary),
          ],
        ),
      ),
    );
  }
}

class _RelayCard extends StatelessWidget {
  final RelayServer? relay;
  final int? pingMs;
  final bool loading;
  final VoidCallback? onTap;

  const _RelayCard({
    required this.relay,
    required this.pingMs,
    required this.loading,
    this.onTap,
  });

  @override
  Widget build(BuildContext context) {
    final title = loading
        ? 'Ищем сервер'
        : relay?.displayRegion ?? 'Сервер не найден';
    final subtitle = loading
        ? 'Загружаем список серверов'
        : relay == null
            ? 'Откройте список серверов, чтобы проверить доступность'
            : relay!.healthy
                ? relay!.id
                : 'Резервный · ${relay!.id}';

    return GestureDetector(
      onTap: onTap,
      child: _GlassCard(
        child: Row(
          children: [
            const Icon(Icons.dns_outlined, size: 26),
            const SizedBox(width: 14),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(title, style: Theme.of(context).textTheme.titleMedium),
                  const SizedBox(height: 4),
                  Text(subtitle, style: Theme.of(context).textTheme.bodySmall),
                ],
              ),
            ),
            if (pingMs != null && pingMs! > 0)
              Text(
                '$pingMs ms',
                style: Theme.of(context).textTheme.titleMedium?.copyWith(
                      color: AppColors.green,
                      fontSize: 15,
                    ),
              ),
            const SizedBox(width: 10),
            const Icon(Icons.signal_cellular_alt_rounded,
                color: AppColors.green, size: 20),
            if (onTap != null) ...[
              const SizedBox(width: 4),
              const Icon(Icons.chevron_right_rounded, color: AppColors.textSecondary),
            ],
          ],
        ),
      ),
    );
  }
}

class _RouteCard extends StatelessWidget {
  final bool autoMode;
  final ValueChanged<bool> onAutoModeChanged;

  const _RouteCard({
    required this.autoMode,
    required this.onAutoModeChanged,
  });

  @override
  Widget build(BuildContext context) {
    return _GlassCard(
      child: Row(
        children: [
          const Icon(Icons.hub_outlined, size: 26),
          const SizedBox(width: 14),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  'Маршрут',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                const SizedBox(height: 4),
                Text(
                  autoMode ? 'Автоматический' : 'Автомаршрутизация выключена',
                  style: Theme.of(context).textTheme.bodySmall,
                ),
              ],
            ),
          ),
          Switch(
            value: autoMode,
            activeColor: AppColors.green,
            onChanged: onAutoModeChanged,
          ),
        ],
      ),
    );
  }
}

class _GlassCard extends StatefulWidget {
  final Widget child;

  const _GlassCard({required this.child});

  @override
  State<_GlassCard> createState() => _GlassCardState();
}

class _GlassCardState extends State<_GlassCard> with SingleTickerProviderStateMixin {
  late final _shine = AnimationController(vsync: this, duration: const Duration(seconds: 8));

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (MediaQuery.disableAnimationsOf(context)) {
      _shine.stop();
    } else if (!_shine.isAnimating) {
      _shine.repeat();
    }
  }

  @override
  void dispose() {
    _shine.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final dark = Theme.of(context).brightness == Brightness.dark;
    final tint = dark ? Colors.white : Colors.black;
    final radius = BorderRadius.circular(18);
    return DecoratedBox(
      decoration: BoxDecoration(
        borderRadius: radius,
        boxShadow: [
          BoxShadow(color: Colors.black.withOpacity(dark ? .35 : .10),
              blurRadius: 24, spreadRadius: -9, offset: const Offset(0, 12)),
        ],
      ),
      child: ClipRRect(
        borderRadius: radius,
        child: BackdropFilter(
          filter: ImageFilter.blur(sigmaX: 14, sigmaY: 14),
          child: DecoratedBox(
            decoration: BoxDecoration(
              borderRadius: radius,
              border: Border.all(color: tint.withOpacity(.23)),
              gradient: LinearGradient(
                begin: Alignment.topLeft, end: Alignment.bottomRight,
                stops: const [0, .46, 1],
                colors: [
                  tint.withOpacity(.19),
                  tint.withOpacity(.09),
                  tint.withOpacity(.045),
                ],
              ),
            ),
            child: Material(
              color: Colors.transparent,
              child: Stack(
                children: [
                  Padding(padding: const EdgeInsets.all(16), child: widget.child),
                  Positioned.fill(
                    child: IgnorePointer(
                      child: AnimatedBuilder(
                        animation: _shine,
                        builder: (context, _) {
                          final x = 2.4 - Curves.easeInOut.transform(_shine.value) * 4.8;
                          return DecoratedBox(
                            decoration: BoxDecoration(
                              gradient: LinearGradient(
                                begin: Alignment(x - .38, -1),
                                end: Alignment(x + .38, 1),
                                colors: [Colors.transparent, tint.withOpacity(.13), Colors.transparent],
                              ),
                              border: Border(top: BorderSide(color: tint.withOpacity(.20))),
                            ),
                          );
                        },
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _AmbientBackground extends StatelessWidget {
  const _AmbientBackground({required this.state});

  final ConnState state;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final dark = theme.brightness == Brightness.dark;
    final glow = switch (state) {
      ConnState.connecting => const Color(0xFF63301C),
      ConnState.connected => const Color(0xFF174C3A),
      _ => const Color(0xFF2E2E30),
    };
    return AnimatedContainer(
      duration: MediaQuery.disableAnimationsOf(context)
          ? Duration.zero
          : const Duration(milliseconds: 900),
      curve: Curves.easeInOutCubic,
      decoration: BoxDecoration(
        gradient: RadialGradient(
          center: const Alignment(.28, -.14),
          radius: .85,
          stops: const [0, .58, 1],
          colors: dark
              ? [glow, const Color(0xFF1F1F21), theme.scaffoldBackgroundColor]
              : [Color.alphaBlend(glow.withOpacity(.10), theme.scaffoldBackgroundColor),
                  theme.scaffoldBackgroundColor, theme.scaffoldBackgroundColor],
        ),
      ),
      child: const SizedBox.expand(),
    );
  }
}
