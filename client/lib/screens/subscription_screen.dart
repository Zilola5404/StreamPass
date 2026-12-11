import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:url_launcher/url_launcher.dart';

import '../services/streampass_api.dart';
import '../theme/app_theme.dart';

/// E06 / BILLING-001 — статус, Plan Catalog с Backend, оплата, история.
class SubscriptionScreen extends StatefulWidget {
  final StreamPassApi api;
  final VoidCallback? onUseAccess;
  final bool embedded;
  const SubscriptionScreen(
      {super.key, required this.api, this.onUseAccess, this.embedded = false});

  @override
  State<SubscriptionScreen> createState() => _SubscriptionScreenState();
}

class _SubscriptionScreenState extends State<SubscriptionScreen>
    with WidgetsBindingObserver {
  SubscriptionInfo? _info;
  List<PlanInfo> _plans = const [];
  List<PaymentRecord> _payments = const [];
  String _selectedPlan = 'personal_basic';
  bool _loadingStatus = true;
  bool _loadingPlans = true;
  bool _loadingPayments = true;
  bool _paymentsFailed = false;
  int _loadGeneration = 0;
  bool _payLoading = false;
  String? _checkoutOrderId;
  bool _remindersAvailable = false;
  bool _remindersEnabled = false;
  bool _savingReminders = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _load();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) {
      _load();
    }
  }

  Future<void> _load() async {
    final generation = ++_loadGeneration;
    setState(() {
      _loadingStatus = true;
      _loadingPlans = true;
      _loadingPayments = true;
      _paymentsFailed = false;
      _error = null;
    });

    await Future.wait([
      _loadSection(
        generation,
        widget.api.fetchSubscription,
        (info) => _info = info,
        () => _error = 'Не удалось загрузить статус подписки',
        () => _loadingStatus = false,
      ),
      _loadSection(
        generation,
        widget.api.fetchPlans,
        (plans) {
          _plans = plans;
          if (plans.isNotEmpty && !plans.any((p) => p.code == _selectedPlan)) {
            _selectedPlan = plans.first.code;
          }
        },
        () => _plans = const [],
        () => _loadingPlans = false,
      ),
      _loadSection(
        generation,
        widget.api.fetchPayments,
        (payments) => _payments = payments,
        () => _paymentsFailed = true,
        () => _loadingPayments = false,
      ),
      _loadSection(
        generation,
        widget.api.fetchSubscriptionReminders,
        (preferences) {
          _remindersAvailable = preferences.available;
          _remindersEnabled = preferences.enabled;
        },
        () {},
        () {},
      ),
    ]);
  }

  Future<void> _loadSection<T>(
    int generation,
    Future<T> Function() fetch,
    void Function(T) apply,
    VoidCallback onFailure,
    VoidCallback onComplete,
  ) async {
    late final VoidCallback update;
    try {
      final result = await fetch();
      update = () => apply(result);
    } catch (_) {
      update = onFailure;
    }
    if (!mounted || generation != _loadGeneration) return;
    setState(() {
      update();
      onComplete();
    });
  }

  Future<void> _setReminders(bool enabled) async {
    setState(() => _savingReminders = true);
    try {
      await widget.api.setSubscriptionReminders(enabled);
      if (mounted) setState(() => _remindersEnabled = enabled);
    } catch (_) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(const SnackBar(
        content: Text('Не удалось изменить настройку напоминаний'),
      ));
    } finally {
      if (mounted) setState(() => _savingReminders = false);
    }
  }

  Future<void> _pay() async {
    if (_payLoading) return;
    if (_plans.isEmpty) {
      setState(() =>
          _error = 'Тарифы недоступны. Обновите экран и попробуйте снова.');
      return;
    }
    setState(() {
      _payLoading = true;
      _error = null;
    });
    String? orderId;
    try {
      final plan = _selectedPlan;
      orderId = await widget.api.createOrder(plan);
      final url =
          await widget.api.createPayment(planCode: plan, orderId: orderId);
      if (!mounted) return;
      setState(() => _checkoutOrderId = orderId);
      final uri = Uri.parse(url);
      final opened = await launchUrl(uri, mode: LaunchMode.externalApplication);
      if (!opened) throw Exception('launch failed');
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(
            content: Text(
              'После оплаты вернитесь в приложение — статус обновится автоматически.',
            ),
            duration: Duration(seconds: 5),
          ),
        );
      }
    } catch (e) {
      if (!mounted) return;
      setState(() {
        if (e is ApiException && e.statusCode == 409) {
          _checkoutOrderId = orderId;
          _error = 'Заказ уже обрабатывается. Обновите статус оплаты.';
        } else {
          if (_checkoutOrderId == orderId) _checkoutOrderId = null;
          _error = 'Не удалось открыть страницу оплаты. Попробуйте снова.';
        }
      });
    } finally {
      if (mounted) setState(() => _payLoading = false);
    }
  }

  String? get _checkoutStatus {
    final orderId = _checkoutOrderId;
    if (orderId == null) return null;
    final attempts = _payments.where((payment) => payment.orderId == orderId);
    for (final status in const ['SUCCEEDED', 'PENDING', 'REFUNDED', 'FAILED']) {
      if (attempts.any((payment) => payment.status.toUpperCase() == status)) {
        return status;
      }
    }
    return 'PENDING';
  }

  String _fmtDate(DateTime d) {
    final local = d.toLocal();
    final dd = local.day.toString().padLeft(2, '0');
    final mm = local.month.toString().padLeft(2, '0');
    return '$dd.$mm.${local.year}';
  }

  String _statusLabel(String status) {
    switch (status.toUpperCase()) {
      case 'SUCCEEDED':
        return 'Оплачен';
      case 'PENDING':
        return 'Ожидает';
      case 'FAILED':
        return 'Ошибка';
      case 'REFUNDED':
        return 'Возвращён';
      default:
        return status;
    }
  }

  String _paymentAmountLabel(PaymentRecord p) {
    if (_plans.isNotEmpty && _plans.first.currency == 'XTR') {
      return '${p.amountRub} ⭐';
    }
    return '${p.amountRub} ₽';
  }

  String get _payButtonLabel {
    if (_loadingPlans) return 'Загружаем тарифы…';
    if (_plans.isEmpty) return 'Оплата недоступна';
    if (_plans.every((p) => p.currency == 'XTR')) {
      return 'Оплатить через Telegram';
    }
    return 'Перейти к оплате';
  }

  Future<void> _showReferral() async {
    final incomingCode = _info?.referralCode ?? '';
    final code = RegExp(r'^[0-9A-HJKMNP-TV-Z]{8}$').hasMatch(incomingCode)
        ? incomingCode
        : '';
    final rotate = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: const Text('Приведи друга'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text(
                'Друг вводит твой код при регистрации. Когда он оплатит тариф на месяц или дольше, ты получишь 3 дня доступа. До пяти бонусов за календарный месяц.'),
            const SizedBox(height: 12),
            if (code.isEmpty)
              const Text('Код пока недоступен. Обнови экран подписки.')
            else
              SelectableText(code),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialogContext),
            child: const Text('Закрыть'),
          ),
          if (code.isNotEmpty)
            TextButton(
              onPressed: () => Navigator.pop(dialogContext, true),
              child: const Text('Заменить код'),
            ),
          if (code.isNotEmpty)
            TextButton(
              onPressed: () async {
                await Clipboard.setData(ClipboardData(text: code));
                if (!dialogContext.mounted) return;
                Navigator.pop(dialogContext);
                if (mounted) {
                  ScaffoldMessenger.of(context).showSnackBar(
                    const SnackBar(content: Text('Код приглашения скопирован')),
                  );
                }
              },
              child: const Text('Скопировать код'),
            ),
        ],
      ),
    );
    if (rotate != true || !mounted) return;
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Заменить код?'),
        content: const Text(
            'Старый код перестанет действовать при новых регистрациях.'),
        actions: [
          TextButton(
              onPressed: () => Navigator.pop(context, false),
              child: const Text('Отмена')),
          TextButton(
              onPressed: () => Navigator.pop(context, true),
              child: const Text('Заменить')),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    try {
      await widget.api.rotateReferralCode();
      if (!mounted) return;
      await _load();
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Код приглашения обновлён')),
      );
    } catch (_) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Не удалось обновить код приглашения')),
      );
    }
  }

  Future<void> _showPlanDetails(String title, String detail) =>
      showDialog<void>(
        context: context,
        builder: (context) => AlertDialog(
          title: Text(title),
          content: Text(
              '$detail. Оплата станет доступна после загрузки этого тарифа из каталога.'),
          actions: [
            TextButton(
                onPressed: () => Navigator.pop(context),
                child: const Text('Закрыть')),
            TextButton(
              onPressed: () {
                Navigator.pop(context);
                _load();
              },
              child: const Text('Обновить тарифы'),
            ),
          ],
        ),
      );

  Widget _buildPaidPlan(PlanInfo plan, {String? title, bool wide = false}) {
    final selected = plan.code == _selectedPlan;
    final monthly = _plans
        .where((p) =>
            p.periodDays == 30 &&
            p.currency == plan.currency &&
            p.maxDevices == plan.maxDevices &&
            p.maxUsers == plan.maxUsers &&
            p.amountRub > 0)
        .firstOrNull;
    final comparison =
        plan.periodDays == 365 && monthly != null ? monthly.amountRub * 12 : 0;
    final discount = comparison > plan.amountRub && plan.amountRub > 0
        ? ((comparison - plan.amountRub) * 100 ~/ comparison)
        : 0;
    return _PlanCard(
      icon: Icons.calendar_today_outlined,
      title: title ?? plan.title,
      detail: plan.maxDevices > 0
          ? 'До ${plan.maxDevices} ${plan.maxDevices == 1 ? 'устройства' : 'устройств'}'
          : plan.description.isNotEmpty
              ? plan.description
              : switch (plan.periodDays) {
                  1 => 'Максимальная гибкость',
                  30 => 'Выгодно и удобно',
                  365 => 'Доступ на весь год',
                  _ => '${plan.periodDays} дн.',
                },
      trailing: '${plan.priceLabel} / ${switch (plan.periodDays) {
        1 => 'день',
        30 => 'мес.',
        365 => 'год',
        _ => '${plan.periodDays} дн.',
      }}',
      badge: discount > 0
          ? '−$discount%'
          : title == 'На месяц'
              ? 'Популярный'
              : null,
      widePlan: wide,
      paidPlan: true,
      selected: selected,
      onTap:
          _payLoading ? null : () => setState(() => _selectedPlan = plan.code),
    );
  }

  void _useTrial() {
    if (_info?.isActive == true) {
      if (widget.onUseAccess != null) {
        widget.onUseAccess!();
      } else {
        Navigator.maybePop(context);
      }
      return;
    }
    showDialog<void>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('3 дня бесплатно'),
        content: Text(_info?.isTrialExpired == true
            ? 'Пробный период завершился. Выберите тариф, чтобы продолжить.'
            : 'Пробный доступ активируется автоматически при регистрации нового аккаунта.'),
        actions: [
          TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('Понятно'))
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final trialExpired = _info?.isTrialExpired == true;

    return Scaffold(
      backgroundColor: AppColors.bg,
      appBar: AppBar(
        automaticallyImplyLeading: !widget.embedded,
        title: Image.asset('assets/razgon/header.png',
            width: 158,
            height: 36,
            fit: BoxFit.contain,
            semanticLabel: 'StreamPass'),
        backgroundColor: AppColors.bg,
        foregroundColor: AppColors.textPrimary,
        surfaceTintColor: Colors.transparent,
        elevation: 0,
        scrolledUnderElevation: 0,
      ),
      body: RefreshIndicator(
        onRefresh: _load,
        child: DecoratedBox(
          decoration: const BoxDecoration(
            gradient: RadialGradient(
              center: Alignment(.45, -.75),
              radius: 1.1,
              colors: [Color(0xFF353435), Color(0xFF161617), Color(0xFF101011)],
            ),
          ),
          child: ListView(
            physics: const AlwaysScrollableScrollPhysics(),
            padding: const EdgeInsets.all(20),
            children: [
              const _SubscriptionHero(),
              const SizedBox(height: 16),
              _OfferBanner(
                icon: Icons.card_giftcard_rounded,
                title: trialExpired
                    ? 'Пробный период завершён'
                    : 'Попробуйте бесплатно!',
                detail: _info?.isTrial == true && _info?.isActive == true
                    ? 'Пробный доступ уже активен'
                    : '3 дня полного доступа ко всем возможностям',
                action: _info?.isActive == true
                    ? 'К подключению'
                    : 'Начать бесплатно',
                onPressed: _useTrial,
              ),
              if (_error != null) ...[
                const SizedBox(height: 16),
                Text(_error!, style: const TextStyle(color: AppColors.danger)),
              ],
              const SizedBox(height: 24),
              Text(
                'Выберите подходящий тариф',
                style: Theme.of(context).textTheme.headlineSmall,
              ),
              const SizedBox(height: 12),
              LayoutBuilder(
                builder: (context, constraints) {
                  final columns = constraints.maxWidth >= 720 ? 3 : 1;
                  final width =
                      (constraints.maxWidth - (columns - 1) * 12) / columns;
                  final cards = <Widget>[
                    for (final (days, title, detail) in const [
                      (1, 'На день', '24 часа доступа'),
                      (30, 'На месяц', '30 дней доступа'),
                      (365, 'На год', '365 дней доступа'),
                    ]) ...[
                      if (!_plans.any((plan) => plan.periodDays == days))
                        _PlanCard(
                          icon: Icons.calendar_today_outlined,
                          title: title,
                          detail: detail,
                          trailing: _loadingPlans
                              ? 'Уточняем цену…'
                              : 'Оплата недоступна',
                          onTap: () => _showPlanDetails(title, detail),
                          widePlan: columns == 3,
                          paidPlan: true,
                        ),
                      for (final plan in _plans
                          .where((plan) => plan.periodDays == days)
                          .take(1))
                        _buildPaidPlan(plan, title: title, wide: columns == 3),
                    ],
                    for (final days in const [1, 30, 365])
                      for (final plan
                          in _plans.where((p) => p.periodDays == days).skip(1))
                        _buildPaidPlan(plan, wide: columns == 3),
                    for (final plan in _plans
                        .where((p) => ![1, 30, 365].contains(p.periodDays)))
                      _buildPaidPlan(plan, wide: columns == 3),
                  ];
                  return Wrap(
                    spacing: 12,
                    runSpacing: 4,
                    children: [
                      for (final card in cards)
                        SizedBox(width: width, child: card),
                    ],
                  );
                },
              ),
              const SizedBox(height: 16),
              SizedBox(
                width: double.infinity,
                child: ElevatedButton(
                  onPressed: (_payLoading || _loadingPlans || _plans.isEmpty)
                      ? null
                      : _pay,
                  child: _payLoading
                      ? const SizedBox(
                          height: 20,
                          width: 20,
                          child: CircularProgressIndicator(
                            strokeWidth: 2,
                            color: AppColors.bg,
                          ),
                        )
                      : Text(_payButtonLabel),
                ),
              ),
              if (_plans.isNotEmpty &&
                  _plans.every((p) => p.currency == 'XTR')) ...[
                const SizedBox(height: 8),
                Text(
                  'Счёт откроется в Telegram (Stars).',
                  style: Theme.of(context).textTheme.bodySmall,
                ),
              ],
              if (_checkoutStatus case final String status) ...[
                const SizedBox(height: 8),
                Text(
                  switch (status) {
                    'SUCCEEDED' => 'Оплата подтверждена',
                    'REFUNDED' => 'Платёж возвращён',
                    'FAILED' => 'Оплата не прошла',
                    _ => 'Ожидаем подтверждение оплаты',
                  },
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                if (status == 'PENDING')
                  TextButton(
                    onPressed: _loadingPayments ? null : _load,
                    child: const Text('Обновить статус оплаты'),
                  ),
              ],
              const SizedBox(height: 18),
              _OfferBanner(
                icon: Icons.person_add_alt_1_rounded,
                title: 'Приведи друга и получи 3 дня бесплатно!',
                detail: 'Бонус за оплату другом тарифа на месяц или дольше.',
                action: 'Код приглашения',
                onPressed: _showReferral,
              ),
              const SizedBox(height: 24),
              if (_loadingStatus && _info == null)
                const Text('Загружаем статус подписки…')
              else if (_info != null)
                _StatusCard(info: _info),
              if (_remindersAvailable || _remindersEnabled)
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  title: const Text('Напоминать по email'),
                  subtitle: const Text('Письмо за сутки до окончания доступа'),
                  value: _remindersEnabled,
                  onChanged: _savingReminders ? null : _setReminders,
                ),
              const SizedBox(height: 24),
              Text('История платежей',
                  style: Theme.of(context).textTheme.titleMedium),
              const SizedBox(height: 12),
              if (_loadingPayments && _payments.isEmpty)
                const Text('Загружаем историю платежей…')
              else if (_paymentsFailed && _payments.isEmpty)
                const Text('Не удалось загрузить историю платежей')
              else if (_payments.isEmpty)
                const Text(
                  'Платежей пока нет',
                  style: TextStyle(color: AppColors.textSecondary),
                )
              else
                ..._payments.map((p) {
                  final label = _paymentAmountLabel(p);
                  return ListTile(
                    contentPadding: EdgeInsets.zero,
                    title: Text('$label · ${_statusLabel(p.status)}'),
                    subtitle: Text(
                      p.createdAt != null ? _fmtDate(p.createdAt!) : p.id,
                      style: const TextStyle(color: AppColors.textSecondary),
                    ),
                  );
                }),
            ],
          ),
        ),
      ),
    );
  }
}

class _SubscriptionHero extends StatelessWidget {
  const _SubscriptionHero();

  @override
  Widget build(BuildContext context) {
    const features = [
      (Icons.bolt_rounded, 'Высокая скорость'),
      (Icons.verified_user_outlined, 'Стабильное соединение'),
      (Icons.devices_outlined, 'На Windows и Android'),
    ];
    return LayoutBuilder(builder: (context, constraints) {
      final wide = constraints.maxWidth >= 720;
      final content = Column(
        crossAxisAlignment:
            wide ? CrossAxisAlignment.start : CrossAxisAlignment.center,
        children: [
          const Text('ПОДПИСКА STREAMPASS',
              style: TextStyle(
                  color: AppColors.accent,
                  letterSpacing: 3,
                  fontWeight: FontWeight.w800)),
          const SizedBox(height: 8),
          Text('Быстрый и стабильный доступ',
              textAlign: wide ? TextAlign.start : TextAlign.center,
              style: Theme.of(context).textTheme.headlineSmall?.copyWith(
                  fontSize: wide ? 34 : 24,
                  fontWeight: FontWeight.w800,
                  height: 1.1,
                  color: AppColors.textPrimary)),
          const SizedBox(height: 18),
          Row(children: [
            for (final (icon, label) in features)
              Expanded(
                  child: Container(
                margin: const EdgeInsets.symmetric(horizontal: 3),
                padding: const EdgeInsets.all(8),
                decoration: BoxDecoration(
                  color: const Color(0x0BFFFFFF),
                  borderRadius: BorderRadius.circular(14),
                  border: Border.all(color: const Color(0x1AFFFFFF)),
                ),
                child: Column(children: [
                  Icon(icon, color: AppColors.accent, size: 25),
                  const SizedBox(height: 6),
                  Text(label,
                      textAlign: TextAlign.center,
                      style: const TextStyle(
                          fontSize: 12, color: AppColors.textPrimary)),
                ]),
              )),
          ]),
        ],
      );
      if (!wide) return content;
      return Row(children: [
        Expanded(flex: 2, child: content),
        Expanded(
            child: Image.asset('assets/razgon/logo.webp',
                height: 208, excludeFromSemantics: true)),
      ]);
    });
  }
}

class _OfferBanner extends StatelessWidget {
  const _OfferBanner(
      {required this.icon,
      required this.title,
      required this.detail,
      required this.action,
      required this.onPressed});
  final IconData icon;
  final String title, detail, action;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(builder: (context, constraints) {
      final wide = constraints.maxWidth >= 650;
      return Material(
        color: Colors.transparent,
        child: Ink(
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(18),
            border: Border.all(color: const Color(0xAAFF7628)),
            gradient: const RadialGradient(
              center: Alignment(.45, 1.45),
              radius: 1.28,
              colors: [Color(0xFF71320D), Color(0xFF302218), Color(0xFF211F1E)],
            ),
          ),
          child: InkWell(
            onTap: onPressed,
            borderRadius: BorderRadius.circular(18),
            child: Padding(
              padding: const EdgeInsets.all(15),
              child: Row(children: [
                Icon(icon, color: AppColors.accent, size: wide ? 45 : 33),
                const SizedBox(width: 12),
                Expanded(
                    child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(title,
                        style: const TextStyle(
                            color: AppColors.textPrimary,
                            fontSize: 16,
                            fontWeight: FontWeight.w800)),
                    Text(detail,
                        style: const TextStyle(
                            color: AppColors.textSecondary, fontSize: 13)),
                  ],
                )),
                if (wide) ...[
                  const SizedBox(width: 12),
                  ElevatedButton(onPressed: onPressed, child: Text(action)),
                ] else
                  const Icon(Icons.chevron_right, color: AppColors.textPrimary),
              ]),
            ),
          ),
        ),
      );
    });
  }
}

class _PlanCard extends StatelessWidget {
  const _PlanCard(
      {required this.icon,
      required this.title,
      required this.detail,
      this.trailing,
      this.badge,
      this.selected = false,
      this.onTap,
      this.widePlan = false,
      this.paidPlan = false});
  final IconData icon;
  final String title, detail;
  final String? trailing, badge;
  final bool selected, widePlan, paidPlan;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final radius = BorderRadius.circular(18);
    final featured = selected || badge == 'Популярный';
    final price = Text(trailing ?? '',
        textAlign: widePlan ? TextAlign.start : TextAlign.end,
        style: TextStyle(
            color: AppColors.textPrimary,
            fontWeight: FontWeight.w800,
            fontSize: widePlan ? 21 : 13));
    final heading = Row(children: [
      Container(
        padding: const EdgeInsets.all(8),
        decoration: BoxDecoration(
            color: const Color(0x24FF7628),
            borderRadius: BorderRadius.circular(10)),
        child: Icon(icon, color: AppColors.accent, size: 22),
      ),
      const SizedBox(width: 9),
      Expanded(
          child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (badge != null)
            Text(badge!,
                style: TextStyle(
                    fontSize: 11,
                    fontWeight: FontWeight.w800,
                    color: badge!.startsWith('−')
                        ? AppColors.green
                        : AppColors.accent)),
          Text(title,
              style: const TextStyle(
                  color: AppColors.textPrimary,
                  fontSize: 17,
                  fontWeight: FontWeight.w800)),
          Text(detail,
              style: const TextStyle(
                  color: AppColors.textSecondary, fontSize: 12)),
        ],
      )),
    ]);
    return Padding(
      padding: const EdgeInsets.only(bottom: 8),
      child: AnimatedContainer(
        duration: MediaQuery.disableAnimationsOf(context)
            ? Duration.zero
            : const Duration(milliseconds: 260),
        curve: Curves.easeOutCubic,
        decoration: BoxDecoration(
          borderRadius: radius,
          border: Border.all(
              color: featured ? AppColors.accent : const Color(0x42FFFFFF)),
          gradient: LinearGradient(
              begin: Alignment.topLeft,
              end: Alignment.bottomRight,
              colors: featured
                  ? const [Color(0xFF503019), Color(0xFF1C1816)]
                  : const [Color(0xFF303031), Color(0xFF1C1C1D)]),
          boxShadow: featured
              ? const [
                  BoxShadow(
                      color: Color(0x48FF6B12),
                      blurRadius: 16,
                      spreadRadius: -4),
                ]
              : const [
                  BoxShadow(
                      color: Color(0x50000000),
                      blurRadius: 12,
                      offset: Offset(0, 6))
                ],
        ),
        child: Material(
          color: Colors.transparent,
          child: Semantics(
            label: [
              title,
              detail,
              if (trailing != null) trailing!,
              if (badge != null) badge!,
            ].join(', '),
            button: onTap != null,
            enabled: onTap != null,
            selected: paidPlan ? selected : null,
            onTap: onTap,
            excludeSemantics: true,
            child: InkWell(
              borderRadius: radius,
              onTap: onTap,
              child: Padding(
                padding: const EdgeInsets.all(13),
                child: widePlan
                    ? Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          heading,
                          const SizedBox(height: 13),
                          price,
                          const SizedBox(height: 11),
                          OutlinedButton(
                            onPressed: onTap,
                            style: OutlinedButton.styleFrom(
                              foregroundColor: selected
                                  ? AppColors.bg
                                  : AppColors.textPrimary,
                              backgroundColor: selected
                                  ? AppColors.accent
                                  : const Color(0x12FFFFFF),
                            ),
                            child: Text(selected ? '✓ Выбран' : 'Выбрать'),
                          ),
                        ],
                      )
                    : Row(children: [
                        Expanded(child: heading),
                        if (trailing != null) ...[
                          const SizedBox(width: 8),
                          Flexible(child: price),
                        ],
                        if (onTap != null)
                          Icon(
                              selected
                                  ? Icons.check_rounded
                                  : Icons.chevron_right_rounded,
                              color: selected
                                  ? AppColors.accent
                                  : AppColors.textPrimary),
                      ]),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _StatusCard extends StatelessWidget {
  final SubscriptionInfo? info;
  const _StatusCard({required this.info});

  @override
  Widget build(BuildContext context) {
    final active = info?.isActive ?? false;
    final until = info?.activeUntil;
    final status = (info?.status ?? '').toUpperCase();
    final timeLeft = until?.difference(DateTime.now());
    final expiringSoon = active &&
        timeLeft != null &&
        !timeLeft.isNegative &&
        timeLeft <= const Duration(days: 1);

    String title;
    if (status == 'TRIAL') {
      title = 'Пробный период';
    } else if (status == 'CANCELED' && active) {
      title = 'Подписка отменена';
    } else if (active) {
      title = 'Подписка активна';
    } else {
      title = 'Подписка не активна';
    }

    return Container(
      width: double.infinity,
      padding: const EdgeInsets.all(20),
      decoration: BoxDecoration(
        color: AppColors.surface,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(color: Colors.white.withOpacity(0.08)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Icon(Icons.workspace_premium_rounded,
                  color: active ? AppColors.amber : AppColors.textSecondary),
              const SizedBox(width: 10),
              Text(title, style: Theme.of(context).textTheme.titleMedium),
            ],
          ),
          if (active && until != null) ...[
            const SizedBox(height: 10),
            Text(
              'Действует до ${_formatDate(until)}',
              style: Theme.of(context).textTheme.bodyMedium,
            ),
          ],
          if (expiringSoon) ...[
            const SizedBox(height: 8),
            Text(
              status == 'TRIAL'
                  ? 'Пробный доступ закончится в течение суток.'
                  : 'Подписка закончится в течение суток.',
              style: Theme.of(context).textTheme.bodyMedium,
            ),
          ],
          if (!active) ...[
            const SizedBox(height: 10),
            Text(
              'Выберите тариф, чтобы продолжить пользоваться StreamPass.',
              style: Theme.of(context).textTheme.bodyMedium,
            ),
          ],
        ],
      ),
    );
  }

  String _formatDate(DateTime d) =>
      '${d.day.toString().padLeft(2, '0')}.${d.month.toString().padLeft(2, '0')}.${d.year}';
}
