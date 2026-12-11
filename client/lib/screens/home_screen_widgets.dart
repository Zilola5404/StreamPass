part of 'home_screen.dart';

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
                ? 'Сервер доступен'
                : 'Резервный сервер';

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
                '$pingMs мс',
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
                  autoMode ? 'Автоматический' : 'Ручной',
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
