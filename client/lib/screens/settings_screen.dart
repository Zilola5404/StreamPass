import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:url_launcher/url_launcher.dart';
import '../build_info.dart';
import '../legal/legal_docs.dart';
import '../theme/app_theme.dart';
import '../services/auth_service.dart';
import '../services/settings_service.dart';
import '../services/streampass_api.dart';
import '../services/vpn_channel.dart';
import '../main.dart' show navigateToLogin, applyAppAppearance;
import 'exclusions_screen.dart';
import 'app_bypass_screen.dart';
import 'diagnostics_screen.dart';
import 'profile_screen.dart';
import 'about_screen.dart';
import '../widgets/tab_page.dart';

class SettingsScreen extends StatefulWidget {
  final StreamPassApi? api;
  final AuthService? authService;

  const SettingsScreen({super.key, this.api, this.authService});

  @override
  State<SettingsScreen> createState() => _SettingsScreenState();
}

class _SettingsScreenState extends State<SettingsScreen> {
  final _service = SettingsService();
  AppSettings _settings = const AppSettings();
  bool _loading = true;
  String? _syncHint;

  @override
  void initState() {
    super.initState();
    _bootstrap();
  }

  Future<void> _bootstrap() async {
    try {
      final local = await _service.load();
      if (!mounted) return;
      setState(() {
        _settings = local;
        _loading = false;
      });
    } catch (_) {
      if (!mounted) return;
      setState(() => _loading = false);
    }
    await _pullExclusions();
  }

  Future<void> _pullExclusions() async {
    final api = widget.api;
    if (api == null) return;
    try {
      final remote = await api.fetchExclusions();
      await _service.setExclusions(remote);
      if (!mounted) return;
      setState(() {
        _settings = _settings.copyWith(exclusions: remote);
        _syncHint = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() => _syncHint = 'Локальный список (синхронизация недоступна)');
    }
  }

  Future<void> _openAbout() async {
    await Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => const AboutScreen(),
    ));
    final local = await _service.load();
    if (mounted) setState(() => _settings = local);
  }

  Future<void> _sendSupportReport() async {
    final state = VpnChannel.lastStatus?.event.name ?? 'unknown';
    final body = 'Версия StreamPass: ${BuildInfo.label}\n'
        'Платформа: ${defaultTargetPlatform.name}\n'
        'Статус соединения: $state\n\n'
        'Опишите, что произошло:\n';
    final address = Uri(
      scheme: 'mailto',
      path: LegalDocs.supportEmail,
      query: 'subject=${Uri.encodeComponent('Отчёт StreamPass')}&body=${Uri.encodeComponent(body)}',
    );
    try {
      if (await launchUrl(address)) return;
    } on PlatformException {
      // No mail app is registered for mailto on this device.
    }
    await Clipboard.setData(ClipboardData(text: body));
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(
      const SnackBar(content: Text('Отчёт скопирован. Отправьте его на ${LegalDocs.supportEmail}.')),
    );
  }

  Future<void> _saveExclusions(List<String> updated) async {
    setState(() => _settings = _settings.copyWith(exclusions: updated));
    await _service.setExclusions(updated);

    final api = widget.api;
    if (api != null) {
      try {
        final saved = await api.putExclusions(updated);
        await _service.setExclusions(saved);
        if (mounted) {
          setState(() {
            _settings = _settings.copyWith(exclusions: saved);
            _syncHint = null;
          });
        }
      } catch (_) {
        if (mounted) {
          setState(() => _syncHint = 'Сохранено локально, сервер недоступен');
        }
      }
    }

    // Hot-reload Decision Engine if VPN is up.
    try {
      final api = widget.api;
      if (api != null) {
        final ruleSet = await api.fetchRules();
        await VpnChannel.updateRules(
          rulesJson: jsonEncode(ruleSet.toJson()),
          exclusionsJson: jsonEncode(updated),
        );
      }
    } catch (_) {
      // Best-effort; connect will reload exclusions next time.
    }
  }

  Future<void> _updateAutostart(bool value) async {
    setState(() => _settings = _settings.copyWith(autostart: value));
    await _service.setAutostart(value);
  }

  Future<void> _updateAutoConnect(bool value) async {
    setState(() => _settings = _settings.copyWith(autoConnect: value));
    await _service.setAutoConnect(value);
  }

  Future<void> _updateAutoRelay(bool value) async {
    setState(() => _settings = _settings.copyWith(autoSelectRelay: value));
    await _service.setAutoSelectRelay(value);
  }

  Future<void> _confirmLogout() async {
    final auth = widget.authService;
    final api = widget.api;
    if (auth == null || api == null) return;

    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Выйти из аккаунта?'),
        content: const Text(
          'Ускоритель будет отключён, и потребуется войти снова.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(ctx).pop(false),
            child: const Text('Отмена'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(ctx).pop(true),
            child: const Text('Выйти'),
          ),
        ],
      ),
    );
    if (ok != true || !mounted) return;

    try {
      await VpnChannel.disconnect();
    } catch (_) {
      // Logout still requires clearing the local session.
    }
    await auth.logout();
    if (!mounted) return;
    navigateToLogin(context, auth, api);
  }

  @override
  Widget build(BuildContext context) {
    if (_loading) {
      return const TabPage(
        title: 'Настройки',
        body: Center(child: CircularProgressIndicator()),
      );
    }

    return TabPage(
      title: 'Настройки',
      body: ListView(
        padding: const EdgeInsets.only(bottom: 28),
        children: [
          _SettingsGroup(
            title: 'Подключение',
            children: [
              SwitchListTile(
                title: const Text('Автозапуск'),
                subtitle: const Text('Запускать StreamPass при включении устройства'),
                value: _settings.autostart,
                activeColor: AppColors.accent,
                onChanged: _updateAutostart,
              ),
              SwitchListTile(
                title: const Text('Автоподключение'),
                subtitle: const Text('Подключаться автоматически при запуске приложения'),
                value: _settings.autoConnect,
                activeColor: AppColors.accent,
                onChanged: _updateAutoConnect,
              ),
              SwitchListTile(
                title: const Text('Автовыбор сервера'),
                subtitle: const Text('Выбирать сервер по задержке и нагрузке'),
                value: _settings.autoSelectRelay,
                activeColor: AppColors.accent,
                onChanged: _updateAutoRelay,
              ),
              SwitchListTile(
                title: const Text('Отправлять диагностику'),
                subtitle: const Text('Режим соединения, задержка и число сбоев. Адреса сайтов не отправляются.'),
                value: _settings.diagnosticsEnabled,
                activeColor: AppColors.accent,
                onChanged: (v) async {
                  await _service.setDiagnosticsEnabled(v);
                  if (!mounted) return;
                  setState(() => _settings = _settings.copyWith(diagnosticsEnabled: v));
                },
              ),
            ],
          ),
          _SettingsGroup(
            title: 'Маршрутизация',
            children: [
              SwitchListTile(
                title: const Text('Весь трафик через сервер'),
                subtitle: const Text('Для приложений, которые используют StreamPass. Переподключитесь после изменения.'),
                value: _settings.networkMode == 'full_relay',
                onChanged: (enabled) async {
                  final mode = enabled ? 'full_relay' : 'split';
                  await _service.setNetworkMode(mode);
                  if (mounted) setState(() => _settings = _settings.copyWith(networkMode: mode));
                },
              ),
              ListTile(
                title: const Text('Исключения'),
                subtitle: Text(
                  _syncHint ??
                      (_settings.exclusions.isEmpty
                          ? 'Нет исключений'
                          : '${_settings.exclusions.length} домен(ов) всегда напрямую'),
                ),
                trailing: const Icon(Icons.chevron_right, color: AppColors.textSecondary),
                onTap: () async {
                  final updated = await Navigator.of(context).push<List<String>>(
                    MaterialPageRoute(
                      builder: (_) => ExclusionsScreen(initial: _settings.exclusions),
                    ),
                  );
                  if (updated != null) {
                    await _saveExclusions(updated);
                  }
                },
              ),
              if (defaultTargetPlatform != TargetPlatform.windows)
                ListTile(
                  title: const Text('Приложения без VPN'),
                  subtitle: Text(
                    _settings.bypassPackages.isEmpty
                        ? 'Дополнительно к встроенному списку (Госуслуги, банки…)'
                        : '${_settings.bypassPackages.length} приложений обходят VPN',
                  ),
                  trailing: const Icon(Icons.chevron_right, color: AppColors.textSecondary),
                  onTap: () async {
                    final updated = await Navigator.of(context).push<List<String>>(
                      MaterialPageRoute(
                        builder: (_) =>
                            AppBypassScreen(initialSelected: _settings.bypassPackages),
                      ),
                    );
                    if (updated != null) {
                      setState(() =>
                          _settings = _settings.copyWith(bypassPackages: updated));
                      await _service.setBypassPackages(updated);
                      if (mounted) {
                        ScaffoldMessenger.of(context).showSnackBar(
                          const SnackBar(
                            content: Text(
                              'Список сохранён. Переподключите StreamPass, чтобы применить.',
                            ),
                          ),
                        );
                      }
                    }
                  },
                ),
            ],
          ),
          _SettingsGroup(
            title: 'Оформление',
            children: [
              ListTile(
                title: const Text('Язык'),
                subtitle: Text(
                  _settings.languageCode == 'ru' ? 'Русский' : _settings.languageCode,
                ),
                trailing: const Icon(Icons.chevron_right, color: AppColors.textSecondary),
                onTap: () {
                  ScaffoldMessenger.of(context).showSnackBar(
                    const SnackBar(content: Text('Пока доступен только русский язык')),
                  );
                },
              ),
              ListTile(
                title: const Text('Тема'),
                subtitle: Text(_themeLabel(_settings.themeMode)),
                trailing: const Icon(Icons.chevron_right, color: AppColors.textSecondary),
                onTap: _pickTheme,
              ),
              SwitchListTile(
                title: const Text('Уведомления о сбоях'),
                subtitle: const Text('Системное уведомление при обрыве соединения'),
                value: _settings.failureNotifications,
                activeColor: AppColors.accent,
                onChanged: (v) async {
                  await _service.setFailureNotifications(v);
                  setState(() => _settings = _settings.copyWith(failureNotifications: v));
                },
              ),
              ListTile(
                title: const Text('О приложении'),
                subtitle: const Text('Версия и номер сборки'),
                trailing: const Icon(Icons.chevron_right, color: AppColors.textSecondary),
                onTap: _openAbout,
              ),
            ],
          ),
          _SettingsGroup(
            title: 'Поддержка',
            children: [
              ListTile(
                title: const Text('Отправить отчёт в поддержку'),
                subtitle: const Text('Версия, платформа и состояние подключения'),
                trailing: const Icon(Icons.chevron_right, color: AppColors.textSecondary),
                onTap: _sendSupportReport,
              ),
              if (_settings.developerMode)
                ListTile(
                  title: const Text('Диагностика разработчика'),
                  trailing: const Icon(Icons.chevron_right, color: AppColors.textSecondary),
                  onTap: () => Navigator.of(context).push(
                    MaterialPageRoute(builder: (_) => const DiagnosticsScreen()),
                  ),
                ),
            ],
          ),
          if (widget.authService != null && widget.api != null)
            _SettingsGroup(
              title: 'Аккаунт',
              children: [
                ListTile(
                  title: const Text('Профиль'),
                  subtitle: const Text('Email, устройства, смена пароля'),
                  leading: const Icon(Icons.person_outline, color: AppColors.textSecondary),
                  trailing: const Icon(Icons.chevron_right, color: AppColors.textSecondary),
                  onTap: () => Navigator.of(context).push(
                    MaterialPageRoute(
                      builder: (_) => ProfileScreen(
                        authService: widget.authService!,
                        api: widget.api!,
                      ),
                    ),
                  ),
                ),
                ListTile(
                  title: const Text('Выйти'),
                  subtitle: const Text('Завершить сеанс на этом устройстве'),
                  leading: const Icon(Icons.logout, color: AppColors.textSecondary),
                  onTap: _confirmLogout,
                ),
              ],
            ),
        ],
      ),
    );
  }

  String _themeLabel(String mode) {
    switch (mode) {
      case 'light':
        return 'Светлая';
      case 'system':
        return 'Как в системе';
      case 'dark':
      default:
        return 'Тёмная';
    }
  }

  Future<void> _pickTheme() async {
    final selected = await showModalBottomSheet<String>(
      context: context,
      backgroundColor: AppColors.surface,
      builder: (ctx) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              title: const Text('Как в системе'),
              onTap: () => Navigator.pop(ctx, 'system'),
            ),
            ListTile(
              title: const Text('Светлая'),
              onTap: () => Navigator.pop(ctx, 'light'),
            ),
            ListTile(
              title: const Text('Тёмная'),
              onTap: () => Navigator.pop(ctx, 'dark'),
            ),
          ],
        ),
      ),
    );
    if (selected == null || !mounted) return;
    await _service.setThemeMode(selected);
    if (!mounted) return;
    setState(() => _settings = _settings.copyWith(themeMode: selected));
    applyAppAppearance(context, themeMode: themeModeFromSetting(selected));
  }
}

class _SettingsGroup extends StatelessWidget {
  final String title;
  final List<Widget> children;
  const _SettingsGroup({required this.title, required this.children});

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 4),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(4, 0, 4, 8),
            child: Text(
              title,
              style: Theme.of(context).textTheme.labelLarge?.copyWith(
                    color: AppColors.textSecondary,
                  ),
            ),
          ),
          Material(
            color: AppColors.surface,
            borderRadius: BorderRadius.circular(18),
            clipBehavior: Clip.antiAlias,
            child: Column(children: children),
          ),
        ],
      ),
    );
  }
}
