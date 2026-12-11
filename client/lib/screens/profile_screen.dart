import 'package:flutter/material.dart';

import '../main.dart' show navigateToLogin;
import '../services/auth_service.dart';
import '../services/streampass_api.dart';
import '../services/vpn_channel.dart';
import '../theme/app_theme.dart';
import '../widgets/password_field.dart';
import 'subscription_screen.dart';

/// E10 — профиль: email, устройства, смена пароля, удаление аккаунта (BL-043/049).
class ProfileScreen extends StatefulWidget {
  final AuthService authService;
  final StreamPassApi api;

  const ProfileScreen({
    super.key,
    required this.authService,
    required this.api,
  });

  @override
  State<ProfileScreen> createState() => _ProfileScreenState();
}

class _ProfileScreenState extends State<ProfileScreen> {
  UserProfile? _profile;
  DeviceList? _devices;
  String? _localDeviceId;
  bool _loading = true;
  String? _error;
  String? _revokingId;

  final _currentPass = TextEditingController();
  final _newPass = TextEditingController();
  final _confirmPass = TextEditingController();
  bool _changingPass = false;
  bool _deleting = false;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _currentPass.dispose();
    _newPass.dispose();
    _confirmPass.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final results = await Future.wait([
        widget.authService.fetchProfile(),
        widget.authService.fetchDevices(),
        widget.authService.localDeviceId(),
      ]);
      if (!mounted) return;
      setState(() {
        _profile = results[0] as UserProfile?;
        _devices = results[1] as DeviceList?;
        _localDeviceId = results[2] as String?;
        _loading = false;
        if (_profile == null) _error = 'Не удалось загрузить профиль';
      });
    } catch (_) {
      if (!mounted) return;
      setState(() {
        _error = 'Не удалось загрузить профиль';
        _loading = false;
      });
    }
  }

  Future<void> _revokeDevice(RegisteredDevice device) async {
    final isCurrent = device.deviceId == _localDeviceId;
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        backgroundColor: AppColors.surface,
        title: Text(isCurrent ? 'Отключить это устройство?' : 'Отключить устройство?'),
        content: Text(
          isCurrent
              ? 'Вы выйдете из аккаунта на этом телефоне.'
              : '«${device.name}» потеряет доступ до следующего входа.',
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Отмена')),
          TextButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Отключить', style: TextStyle(color: AppColors.danger)),
          ),
        ],
      ),
    );
    if (ok != true || !mounted) return;

    setState(() => _revokingId = device.id);
    final result = await widget.authService.revokeDevice(device.id);
    if (!mounted) return;
    setState(() => _revokingId = null);

    if (!result.success) {
      setState(() => _error = result.error ?? 'Не удалось отключить устройство');
      return;
    }
    if (isCurrent) {
      try {
        await VpnChannel.disconnect();
      } catch (_) {
        // Account deletion still requires clearing the local session.
      }
      await widget.authService.clearSession();
      if (!mounted) return;
      navigateToLogin(context, widget.authService, widget.api);
      return;
    }
    await _load();
  }

  Future<void> _changePassword() async {
    final current = _currentPass.text;
    final next = _newPass.text;
    if (next.length < 8) {
      setState(() => _error = 'Пароль должен содержать минимум 8 символов.');
      return;
    }
    if (next != _confirmPass.text) {
      setState(() => _error = 'Новый пароль и подтверждение не совпадают.');
      return;
    }
    setState(() {
      _changingPass = true;
      _error = null;
    });
    final result = await widget.authService.changePassword(current, next);
    if (!mounted) return;
    setState(() => _changingPass = false);
    if (result.success) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Пароль изменён. Войдите снова.')),
      );
      navigateToLogin(context, widget.authService, widget.api);
    } else {
      setState(() => _error = result.error ?? 'Не удалось сменить пароль');
    }
  }

  Future<void> _deleteAccount() async {
    var passwordInput = '';
    final password = await showDialog<String>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (context, update) => AlertDialog(
          backgroundColor: AppColors.surface,
          title: const Text('Удалить аккаунт?'),
          content: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              const Text(
                'Профиль и доступ будут удалены. Записи об оплате сохранятся без связи с аккаунтом.',
              ),
              const SizedBox(height: 12),
              TextField(
                autofocus: true,
                obscureText: true,
                autocorrect: false,
                enableSuggestions: false,
                decoration: const InputDecoration(labelText: 'Текущий пароль'),
                onChanged: (value) => update(() => passwordInput = value),
              ),
            ],
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Отмена'),
            ),
            FilledButton(
              style: FilledButton.styleFrom(backgroundColor: AppColors.danger),
              onPressed: passwordInput.isEmpty
                  ? null
                  : () => Navigator.pop(ctx, passwordInput),
              child: const Text('Удалить'),
            ),
          ],
        ),
      ),
    );
    if (password == null || !mounted) return;

    setState(() => _deleting = true);
    final result = await widget.authService.deleteAccount(password);
    if (!mounted) return;
    if (result.success) {
      try {
        await VpnChannel.disconnect();
      } catch (_) {
        // Continue signing out if the native tunnel reports an error.
      }
      if (!mounted) return;
      navigateToLogin(context, widget.authService, widget.api);
    } else {
      setState(() {
        _deleting = false;
        _error = result.error ?? 'Не удалось удалить аккаунт';
      });
    }
  }

  String _fmt(DateTime? d) {
    if (d == null) return '—';
    final local = d.toLocal();
    return '${local.day.toString().padLeft(2, '0')}.'
        '${local.month.toString().padLeft(2, '0')}.'
        '${local.year}';
  }

  String _fmtDateTime(DateTime? d) {
    if (d == null) return '—';
    final local = d.toLocal();
    return '${_fmt(d)} ${local.hour.toString().padLeft(2, '0')}:'
        '${local.minute.toString().padLeft(2, '0')}';
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('Профиль'),
        backgroundColor: Colors.transparent,
        elevation: 0,
      ),
      body: _loading
          ? const Center(child: CircularProgressIndicator())
          : ListView(
              padding: const EdgeInsets.all(20),
              children: [
                Text('Email', style: Theme.of(context).textTheme.labelLarge),
                const SizedBox(height: 6),
                Text(
                  _profile?.email ?? '—',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                const SizedBox(height: 8),
                Text(
                  'Создан: ${_fmt(_profile?.createdAt)}',
                  style: Theme.of(context).textTheme.bodyMedium,
                ),
                if (_profile?.subscriptionActiveUntil != null) ...[
                  const SizedBox(height: 4),
                  Text(
                    'Подписка до: ${_fmt(_profile!.subscriptionActiveUntil)}',
                    style: Theme.of(context).textTheme.bodyMedium,
                  ),
                ],
                const SizedBox(height: 8),
                TextButton(
                  onPressed: () => Navigator.of(context).push(
                    MaterialPageRoute(
                      builder: (_) => SubscriptionScreen(api: widget.api),
                    ),
                  ),
                  child: const Text('Управление подпиской'),
                ),
                const Divider(height: 36),
                Text('Устройства', style: Theme.of(context).textTheme.titleMedium),
                const SizedBox(height: 4),
                Text(
                  _devices == null
                      ? 'Не удалось загрузить список'
                      : 'Активных: ${_devices!.devices.length} из ${_devices!.maxDevices}',
                  style: Theme.of(context).textTheme.bodyMedium,
                ),
                const SizedBox(height: 12),
                if (_devices != null)
                  for (final d in _devices!.devices) ...[
                    ListTile(
                      contentPadding: EdgeInsets.zero,
                      title: Text(
                        d.deviceId == _localDeviceId ? '${d.name} (это устройство)' : d.name,
                        style: const TextStyle(color: AppColors.textPrimary),
                      ),
                      subtitle: Text(
                        'Вход: ${_fmtDateTime(d.lastSeenAt)}',
                        style: Theme.of(context).textTheme.bodySmall,
                      ),
                      trailing: _revokingId == d.id
                          ? const SizedBox(
                              width: 20,
                              height: 20,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : TextButton(
                              onPressed: () => _revokeDevice(d),
                              child: const Text('Отключить'),
                            ),
                    ),
                  ],
                const Divider(height: 36),
                Text('Смена пароля', style: Theme.of(context).textTheme.titleMedium),
                const SizedBox(height: 12),
                PasswordField(
                  controller: _currentPass,
                  hintText: 'Текущий пароль',
                ),
                const SizedBox(height: 10),
                PasswordField(
                  controller: _newPass,
                  hintText: 'Новый пароль',
                ),
                const SizedBox(height: 10),
                PasswordField(
                  controller: _confirmPass,
                  hintText: 'Повтор нового пароля',
                  textInputAction: TextInputAction.done,
                  onSubmitted: (_) {
                    if (!_changingPass) _changePassword();
                  },
                ),
                const SizedBox(height: 16),
                SizedBox(
                  width: double.infinity,
                  child: ElevatedButton(
                    onPressed: _changingPass ? null : _changePassword,
                    child: _changingPass
                        ? const SizedBox(
                            height: 20,
                            width: 20,
                            child: CircularProgressIndicator(
                              strokeWidth: 2,
                              color: AppColors.bg,
                            ),
                          )
                        : const Text('Сменить пароль'),
                  ),
                ),
                if (_error != null) ...[
                  const SizedBox(height: 16),
                  Text(_error!, style: const TextStyle(color: AppColors.danger)),
                ],
                const Divider(height: 48),
                OutlinedButton(
                  onPressed: _deleting ? null : _deleteAccount,
                  style: OutlinedButton.styleFrom(
                    foregroundColor: AppColors.danger,
                    side: const BorderSide(color: AppColors.danger),
                    padding: const EdgeInsets.symmetric(vertical: 14),
                  ),
                  child: const Text('Удалить аккаунт'),
                ),
              ],
            ),
    );
  }
}
