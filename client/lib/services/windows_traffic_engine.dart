import 'dart:async';

import 'connection_controller.dart';
import 'connection_log.dart';
import 'api_timeouts.dart';
import 'native_vpn_log_level.dart';
import 'streampass_api.dart';
import 'user_facing_errors.dart';
import 'vpn_channel.dart';
import 'windows_core_client.dart';

/// Windows traffic engine (TASK-WIN-001): Wintun sidecar + Decision/Hysteria.
///
/// Owns a single connect session: every connect Future completes with
/// success, error, or disconnect — never left pending forever.
class WindowsTrafficEngine implements WindowsVpnAdapter {
  WindowsTrafficEngine.withCoreFactory(this._createCore);
  static final WindowsTrafficEngine instance =
      WindowsTrafficEngine.withCoreFactory(WindowsCoreClient.new);

  final WindowsCoreClient Function() _createCore;
  final _log = ConnectionLog.instance;
  final _controller = StreamController<VpnStatusUpdate>.broadcast();
  VpnStatusUpdate _last = VpnStatusUpdate(VpnEvent.disconnected);
  WindowsCoreClient? _core;

  /// Generation bumped on each connect/disconnect so stale core events are ignored.
  int _session = 0;
  bool _connecting = false;
  bool _recoveringAfterResume = false;
  String _networkMode = 'split';
  Future<bool>? _inFlight;
  Timer? _trafficWatchdog;

  @override
  Stream<VpnStatusUpdate> get statusStream => _controller.stream;
  VpnStatusUpdate get last => _last;

  @override
  void ensureStarted() {
    // Do not re-broadcast disconnected — that floods listeners on every attach.
  }

  @override
  Future<bool> connect(
    RelayServer server, {
    String rulesJson = '',
    String exclusionsJson = '',
    int mtu = 1400,
    String networkMode = 'split',
    bool blockUdp443 = false,
  }) {
    final existing = _inFlight;
    if (existing != null) {
      _log.warn('vpn', 'connect ignored — already in progress', {
        'relayId': server.id,
      });
      // Coalesce: wait for the same Future instead of leaving a second caller
      // with no completion path of its own.
      return existing;
    }

    final op = _connectOnce(
      server,
      rulesJson: rulesJson,
      exclusionsJson: exclusionsJson,
      mtu: mtu,
      networkMode: networkMode,
      blockUdp443: blockUdp443,
    );
    _inFlight = op;
    return op.whenComplete(() {
      if (identical(_inFlight, op)) {
        _inFlight = null;
      }
    });
  }

  Future<bool> _connectOnce(
    RelayServer server, {
    required String rulesJson,
    required String exclusionsJson,
    required int mtu,
    required String networkMode,
    required bool blockUdp443,
  }) async {
    final session = ++_session;
    _networkMode = networkMode;
    _connecting = true;
    _cancelTrafficWatchdog();
    ConnectionController.instance.clearTrafficReady();

    _log.info('vpn', '[CONNECT] session=$session', {
      'platform': 'windows',
      'relayId': server.id,
      'host': server.host,
      'mtu': '$mtu',
      'networkMode': networkMode,
    });
    _emit(VpnStatusUpdate(VpnEvent.connecting, relayName: server.id));

    try {
      final core = await _ensureCore(session);
      await core.startTunnel(
        server: server,
        rulesJson: rulesJson,
        exclusionsJson: exclusionsJson,
        networkMode: networkMode,
        mtu: mtu,
        blockUdp443: blockUdp443,
      );
      if (session != _session) {
        throw VpnConnectException('connect superseded by newer session');
      }
      _connecting = false;
      // The core reports connected after the relay handshake, or after
      // interface startup for the explicit direct diagnostic mode.
      if (_last.event == VpnEvent.connecting) {
        _armTrafficWatchdog(session, server.id);
      }
      return true;
    } on VpnConnectException catch (e) {
      await _failSession(session, server.id, e.message);
      if (_core != null && !_core!.isAttached) {
        _core = null;
      }
      rethrow;
    } on TimeoutException {
      final msg = UserFacingErrors.connectFailed;
      await _failSession(session, server.id, msg);
      throw VpnConnectException(msg);
    } catch (e) {
      final msg = UserFacingErrors.map(e, fallback: UserFacingErrors.connectFailed);
      await _failSession(session, server.id, msg);
      throw VpnConnectException(msg);
    } finally {
      if (session == _session) {
        _connecting = false;
      }
    }
  }

  Future<WindowsCoreClient> _ensureCore(int session) async {
    final existing = _core;
    _log.info('vpn', '[CORE] reuse_check', {
      'session': '$session',
      'attached': '${existing?.isAttached ?? false}',
    });
    if (existing != null && existing.isAttached) {
      try {
        await existing.ping().timeout(const Duration(seconds: 2));
        if (session != _session) {
          throw VpnConnectException('connect cancelled');
        }
        existing.setStatusListener((update) => _onCoreStatus(session, update));
        _log.info('vpn', '[CORE] ping=ok — reuse');
        return existing;
      } catch (_) {
        if (session != _session) {
          throw VpnConnectException('connect cancelled');
        }
        _log.warn('vpn', '[CORE] ping=failed — cleanup then respawn');
        await existing.dispose();
        if (identical(_core, existing)) {
          _core = null;
        }
      }
    } else if (existing != null) {
      _log.info('vpn', '[CORE] stale_session_cleanup');
      await existing.dispose();
      if (identical(_core, existing)) {
        _core = null;
      }
    }
    if (session != _session) {
      throw VpnConnectException('connect cancelled');
    }
    final core = _createCore();
    _core = core;
    await core.ensureStarted(
      onStatus: (update) => _onCoreStatus(session, update),
      onLog: _onNativeLog,
    );
    return core;
  }

  void _onCoreStatus(int session, VpnStatusUpdate update) {
    if (session != _session) return;
    // Tear-down of a previous tunnel must not yank UI out of connecting.
    if (_connecting &&
        (update.event == VpnEvent.disconnected ||
            update.event == VpnEvent.connecting)) {
      return;
    }
    // Issue #4: async relay handshake failure must tear TUN (no blackhole).
    if (update.event == VpnEvent.error) {
      final mapped = UserFacingErrors.map(
        update.errorMessage,
        fallback: UserFacingErrors.connectFailed,
      );
      unawaited(_failSession(session, update.relayName ?? '', mapped));
      return;
    }
    if (update.event == VpnEvent.connected) {
      _cancelTrafficWatchdog();
    }
    _emit(update);
  }

  Future<void> _failSession(int session, String relayId, String message) async {
    if (session != _session) return;
    _connecting = false;
    _cancelTrafficWatchdog();
    ConnectionController.instance.clearTrafficReady();
    var msg = UserFacingErrors.map(message, fallback: UserFacingErrors.connectFailed);
    if (message.contains('администратора') ||
        message.toLowerCase().contains('access is denied')) {
      msg =
          'Нужны права администратора для Wintun (подтвердите UAC). '
          'Если сайты не открывались после прошлого сеанса: '
          'route delete 0.0.0.0 mask 0.0.0.0 10.10.0.2';
    }
    _emit(VpnStatusUpdate(
      VpnEvent.error,
      relayName: relayId,
      errorMessage: msg,
    ));
    // Soft fail: reset tunnel session; keep elevated core to avoid UAC churn.
    try {
      await _core?.resetConnectionSession(killCoreIfUnresponsive: true);
    } catch (_) {
      // The state check below can still discard a detached core.
    }
    if (_core != null && !_core!.isAttached) {
      _core = null;
    }
  }

  void _armTrafficWatchdog(int session, String relayId) {
    // Bound the handshake wait. A connected tunnel may legitimately be idle.
    _cancelTrafficWatchdog();
    _trafficWatchdog = Timer(ApiTimeouts.trafficReady, () {
      if (session != _session) return;
      if (_last.event != VpnEvent.connecting) return;
      _log.warn('vpn', 'relay handshake timeout — tearing down', {
        'session': '$session',
        'relayId': relayId,
      });
      unawaited(_failSession(
        session,
        relayId,
        UserFacingErrors.connectFailed,
      ));
    });
  }

  void _cancelTrafficWatchdog() {
    _trafficWatchdog?.cancel();
    _trafficWatchdog = null;
  }

  /// Issue #2: after Windows sleep/wake or NIC change — rehandshake relay in-place.
  Future<void> recoverAfterResume() async {
    final core = _core;
    if (core == null ||
        !core.isAttached ||
        _connecting ||
        _recoveringAfterResume ||
        _networkMode == 'direct_test' ||
        _last.event != VpnEvent.connected) {
      return;
    }
    _recoveringAfterResume = true;
    _log.info('vpn', '[lifecycle] recover after resume');
    ConnectionController.instance.clearTrafficReady();
    try {
      await core.recoverTunnel();
    } catch (e) {
      _log.warn('vpn', 'recover failed', {'error': '$e'});
    } finally {
      _recoveringAfterResume = false;
    }
  }

  @override
  Future<void> disconnect() async {
    final session = ++_session;
    _connecting = false;
    _inFlight = null;
    _cancelTrafficWatchdog();
    _log.info('vpn', 'DISCONNECTED', {
      'platform': 'windows',
      'session': '$session',
    });
    try {
      await _core?.stopTunnel();
    } finally {
      // Keep process for next connect (one UAC per app session); only stop tunnel.
      ConnectionController.instance.clearTrafficReady();
      _emit(VpnStatusUpdate(VpnEvent.disconnected));
    }
  }

  /// Hard teardown (app exit / tests).
  Future<void> disposeCore() async {
    _session++;
    _connecting = false;
    _inFlight = null;
    _cancelTrafficWatchdog();
    await _core?.dispose();
    _core = null;
    ConnectionController.instance.clearTrafficReady();
    _emit(VpnStatusUpdate(VpnEvent.disconnected));
  }

  @override
  Future<String?> updateRules({
    required String rulesJson,
    required String exclusionsJson,
  }) async {
    final err = await _core?.updateRules(
      rulesJson: rulesJson,
      exclusionsJson: exclusionsJson,
    );
    _log.info('vpn', 'RULES_LOADED', {
      'platform': 'windows',
      'applied': err == null ? 'true' : 'false',
      'bytes': '${rulesJson.length}',
      if (err != null) 'error': err,
    });
    return err;
  }

  void _onNativeLog(String line) {
    final level = classifyNativeVpnLog(line);
    if (level == ConnectionLogLevel.error) {
      _log.error('vpn', line);
    } else if (level == ConnectionLogLevel.warn) {
      _log.warn('vpn', line);
    } else {
      _log.info('vpn', line);
    }
  }

  void _emit(VpnStatusUpdate update) {
    // Collapse duplicate disconnected / identical consecutive events.
    if (_last.event == update.event &&
        _last.relayName == update.relayName &&
        _last.errorMessage == update.errorMessage &&
        (update.event == VpnEvent.disconnected ||
            update.event == VpnEvent.connecting)) {
      return;
    }
    _last = update;
    VpnChannel.lastStatus = update;
    if (!_controller.isClosed) {
      _controller.add(update);
    }
  }
}
