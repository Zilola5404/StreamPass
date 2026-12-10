import 'package:flutter/material.dart';

import '../build_info.dart';
import '../services/settings_service.dart';
import '../theme/app_theme.dart';

/// E05 «О приложении» (BL-052). Uses stock [AppBar] (no SpAppBar wrappers).
class AboutScreen extends StatefulWidget {
  const AboutScreen({super.key});

  @override
  State<AboutScreen> createState() => _AboutScreenState();
}

class _AboutScreenState extends State<AboutScreen> {
  final _settings = SettingsService();
  int _taps = 0;
  bool _updating = false;

  Future<void> _onVersionTap() async {
    if (_updating || ++_taps < 7) return;
    _updating = true;
    _taps = 0;
    try {
      final enabled = !(await _settings.load()).developerMode;
      await _settings.setDeveloperMode(enabled);
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(
        content: Text(enabled
            ? 'Режим разработчика включён'
            : 'Режим разработчика выключен. Переподключитесь для применения.'),
      ));
    } finally {
      _updating = false;
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('О приложении'),
        backgroundColor: Colors.transparent,
        elevation: 0,
      ),
      body: ListView(
        padding: const EdgeInsets.all(20),
        children: [
          Text('StreamPass', style: Theme.of(context).textTheme.headlineSmall),
          const SizedBox(height: 8),
          Text(
            'Интеллектуальная маршрутизация трафика',
            style: Theme.of(context).textTheme.bodyMedium,
          ),
          const SizedBox(height: 24),
          InkWell(
            onTap: _onVersionTap,
            child: _row(context, 'Версия', BuildInfo.version),
          ),
          _row(context, 'Сборка', '${BuildInfo.buildNumber}'),
        ],
      ),
    );
  }

  Widget _row(BuildContext context, String k, String v) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 8),
      child: Row(
        children: [
          Expanded(
            child: Text(k, style: const TextStyle(color: AppColors.textSecondary)),
          ),
          Text(v, style: Theme.of(context).textTheme.titleMedium),
        ],
      ),
    );
  }
}
