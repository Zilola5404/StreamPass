import 'package:flutter/material.dart';
import '../theme/app_theme.dart';
import '../services/auth_service.dart';
import '../services/settings_service.dart';
import '../services/streampass_api.dart';
import '../widgets/password_field.dart';
import 'main_shell.dart';
import 'forgot_password_screen.dart';
import 'legal_document_screen.dart';

class OnboardingScreen extends StatefulWidget {
  final AuthService authService;
  final StreamPassApi api;
  const OnboardingScreen({
    super.key,
    required this.authService,
    required this.api,
  });

  @override
  State<OnboardingScreen> createState() => _OnboardingScreenState();
}

class _OnboardingScreenState extends State<OnboardingScreen> {
  final _emailCtrl = TextEditingController();
  final _passCtrl = TextEditingController();
  final _referralCtrl = TextEditingController();
  bool _isRegisterMode = false;
  bool _loading = false;
  String? _error;

  Future<void> _submit() async {
    setState(() {
      _loading = true;
      _error = null;
    });

    final result = _isRegisterMode
        ? await widget.authService.register(
            _emailCtrl.text.trim(), _passCtrl.text,
            referralCode: _referralCtrl.text.trim())
        : await widget.authService
            .login(_emailCtrl.text.trim(), _passCtrl.text);

    if (!mounted) return;
    if (result.success) {
      if (_isRegisterMode) {
        final consent = await showDialog<bool>(
          context: context,
          builder: (context) => AlertDialog(
            title: const Text('Отправлять диагностику?'),
            content: const Text(
              'StreamPass получит режим соединения, задержку и сведения о сбоях '
              'без адресов сайтов. Выбор можно изменить в настройках.',
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(context, false),
                child: const Text('Пропустить'),
              ),
              TextButton(
                onPressed: () => Navigator.pop(context, true),
                child: const Text('Разрешить'),
              ),
            ],
          ),
        );
        await SettingsService().setDiagnosticsEnabled(consent == true);
        if (!mounted) return;
      }
      Navigator.of(context).pushReplacement(
        MaterialPageRoute(
          builder: (_) =>
              MainShell(api: widget.api, authService: widget.authService),
        ),
      );
    } else {
      setState(() {
        _loading = false;
        _error = result.error;
      });
    }
  }

  @override
  void dispose() {
    _emailCtrl.dispose();
    _passCtrl.dispose();
    _referralCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: AppColors.bg,
      body: SafeArea(
        child: LayoutBuilder(
          builder: (context, constraints) => SingleChildScrollView(
            child: Center(
              child: ConstrainedBox(
                constraints: BoxConstraints(
                    maxWidth: 440, minHeight: constraints.maxHeight),
                child: Padding(
                  padding:
                      const EdgeInsets.symmetric(horizontal: 28, vertical: 24),
                  child: Column(
                    mainAxisAlignment: MainAxisAlignment.center,
                    mainAxisSize: MainAxisSize.min,
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      // Signature moment: same gradient language as the connect orb,
                      // so the very first screen already teaches the visual identity.
                      ShaderMask(
                        shaderCallback: (bounds) =>
                            AppColors.orbGradient.createShader(bounds),
                        child: Text(
                          'StreamPass',
                          style: Theme.of(context)
                              .textTheme
                              .displayLarge
                              ?.copyWith(color: Colors.white),
                        ),
                      ),
                      const SizedBox(height: 12),
                      Text(
                        'Открывайте зарубежные сайты через сервер StreamPass. '
                        'В автоматическом режиме местный трафик может идти напрямую.',
                        style: Theme.of(context).textTheme.bodyMedium,
                      ),
                      const SizedBox(height: 12),
                      Text(
                        '3 дня бесплатно при регистрации',
                        style: Theme.of(context).textTheme.titleMedium,
                      ),
                      if (Theme.of(context).platform ==
                          TargetPlatform.android) ...[
                        const SizedBox(height: 8),
                        const Text(
                          'При первом подключении Android запросит разрешение VPN для маршрутизации трафика.',
                          style: TextStyle(color: AppColors.textSecondary),
                        ),
                      ],
                      const SizedBox(height: 24),
                      TextField(
                        controller: _emailCtrl,
                        keyboardType: TextInputType.emailAddress,
                        style: const TextStyle(color: AppColors.textPrimary),
                        decoration: const InputDecoration(hintText: 'Email'),
                      ),
                      const SizedBox(height: 12),
                      PasswordField(
                        controller: _passCtrl,
                        hintText: 'Пароль',
                        textInputAction: TextInputAction.done,
                        onSubmitted: (_) {
                          if (!_loading) _submit();
                        },
                      ),
                      if (_isRegisterMode) ...[
                        const SizedBox(height: 12),
                        TextField(
                          controller: _referralCtrl,
                          autocorrect: false,
                          maxLength: 8,
                          decoration: const InputDecoration(
                            labelText: 'Код приглашения (необязательно)',
                            counterText: '',
                          ),
                        ),
                      ],
                      if (_error != null) ...[
                        const SizedBox(height: 12),
                        Container(
                          padding: const EdgeInsets.all(12),
                          decoration: BoxDecoration(
                            color: AppColors.danger.withOpacity(0.12),
                            borderRadius: BorderRadius.circular(10),
                            border: Border.all(
                                color: AppColors.danger.withOpacity(0.35)),
                          ),
                          child: Text(
                            _error!,
                            style: const TextStyle(
                                color: AppColors.danger, fontSize: 13),
                          ),
                        ),
                      ],
                      const SizedBox(height: 20),
                      SizedBox(
                        width: double.infinity,
                        child: ElevatedButton(
                          onPressed: _loading ? null : _submit,
                          child: _loading
                              ? const SizedBox(
                                  height: 20,
                                  width: 20,
                                  child: CircularProgressIndicator(
                                    strokeWidth: 2,
                                    color: AppColors.bg,
                                  ),
                                )
                              : Text(_isRegisterMode
                                  ? 'Создать аккаунт'
                                  : 'Войти'),
                        ),
                      ),
                      const SizedBox(height: 16),
                      if (!_isRegisterMode)
                        Center(
                          child: TextButton(
                            onPressed: () {
                              Navigator.of(context).push(
                                MaterialPageRoute(
                                  builder: (_) => ForgotPasswordScreen(
                                      authService: widget.authService),
                                ),
                              );
                            },
                            child: const Text(
                              'Забыли пароль?',
                              style: TextStyle(color: AppColors.textSecondary),
                            ),
                          ),
                        ),
                      Center(
                        child: TextButton(
                          onPressed: _loading
                              ? null
                              : () => setState(
                                  () => _isRegisterMode = !_isRegisterMode),
                          child: Text(
                            _isRegisterMode
                                ? 'Уже есть аккаунт? Войти'
                                : 'Нет аккаунта? Зарегистрироваться',
                            style:
                                const TextStyle(color: AppColors.textSecondary),
                          ),
                        ),
                      ),
                      if (_isRegisterMode) ...[
                        const SizedBox(height: 8),
                        _LegalAcceptLine(
                          onTerms: () {
                            Navigator.of(context).push(
                              MaterialPageRoute(
                                builder: (_) => LegalDocumentScreen.terms(),
                              ),
                            );
                          },
                          onPrivacy: () {
                            Navigator.of(context).push(
                              MaterialPageRoute(
                                builder: (_) => LegalDocumentScreen.privacy(),
                              ),
                            );
                          },
                          onRefund: () {
                            Navigator.of(context).push(
                              MaterialPageRoute(
                                builder: (_) => LegalDocumentScreen.refund(),
                              ),
                            );
                          },
                        ),
                      ],
                    ],
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _LegalAcceptLine extends StatelessWidget {
  final VoidCallback onTerms;
  final VoidCallback onPrivacy;
  final VoidCallback onRefund;

  const _LegalAcceptLine({
    required this.onTerms,
    required this.onPrivacy,
    required this.onRefund,
  });

  @override
  Widget build(BuildContext context) {
    const base = TextStyle(
      color: AppColors.textSecondary,
      fontSize: 12,
      height: 1.35,
    );
    const link = TextStyle(
      color: AppColors.accent,
      fontSize: 12,
      height: 1.35,
      decoration: TextDecoration.underline,
    );
    return Text.rich(
      TextSpan(
        style: base,
        children: [
          const TextSpan(text: 'Создавая аккаунт, вы принимаете '),
          WidgetSpan(
            alignment: PlaceholderAlignment.baseline,
            baseline: TextBaseline.alphabetic,
            child: GestureDetector(
              onTap: onTerms,
              child: const Text('Условия', style: link),
            ),
          ),
          const TextSpan(text: ', '),
          WidgetSpan(
            alignment: PlaceholderAlignment.baseline,
            baseline: TextBaseline.alphabetic,
            child: GestureDetector(
              onTap: onPrivacy,
              child: const Text('Политику конфиденциальности', style: link),
            ),
          ),
          const TextSpan(text: ' и '),
          WidgetSpan(
            alignment: PlaceholderAlignment.baseline,
            baseline: TextBaseline.alphabetic,
            child: GestureDetector(
              onTap: onRefund,
              child: const Text('правила подписки/возвратов', style: link),
            ),
          ),
          const TextSpan(text: '.'),
        ],
      ),
      textAlign: TextAlign.center,
    );
  }
}
