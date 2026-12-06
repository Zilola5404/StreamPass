import 'package:flutter/material.dart';
import 'package:flutter/foundation.dart';

import '../services/auth_service.dart';
import '../services/streampass_api.dart';

import '../widgets/app_bottom_nav.dart';
import '../layout/adaptive.dart';
import 'home_screen.dart';
import 'servers_screen.dart';
import 'settings_screen.dart';
import 'statistics_screen.dart';
import 'subscription_screen.dart';

/// Root authenticated shell with persistent bottom navigation (all tabs).
class MainShell extends StatefulWidget {
  final StreamPassApi api;
  final AuthService authService;

  const MainShell({
    super.key,
    required this.api,
    required this.authService,
  });

  @override
  State<MainShell> createState() => _MainShellState();
}

class _MainShellState extends State<MainShell> {
  int _index = 0;
  bool _openedPlans = false;
  final _homeKey = GlobalKey<HomeScreenState>();
  final _statsKey = GlobalKey<StatisticsScreenState>();

  void _goToTab(int index) {
    if (index == _index) return;
    setState(() {
      _index = index;
      if (index == 4) _openedPlans = true;
    });
    _afterTab(index);
  }

  void _afterTab(int index) {
    if (index == 0) {
      _homeKey.currentState?.refreshRelayDisplay();
    } else if (index == 1) {
      _statsKey.currentState?.refresh();
    }
  }

  @override
  Widget build(BuildContext context) {
    final wide = defaultTargetPlatform == TargetPlatform.windows ||
        (defaultTargetPlatform != TargetPlatform.android && isWideLayout(context));
    final stack = IndexedStack(
      index: _index,
      sizing: StackFit.expand,
      children: [
        HomeScreen(
          key: _homeKey,
          api: widget.api,
          authService: widget.authService,
          onNavigateTab: _goToTab,
        ),
        StatisticsScreen(key: _statsKey),
        ServersScreen(
          api: widget.api,
          authService: widget.authService,
          mode: ServersScreenMode.tab,
          onSelectionChanged: () =>
              _homeKey.currentState?.refreshRelayDisplay(),
        ),
        SettingsScreen(
          api: widget.api,
          authService: widget.authService,
        ),
        if (_openedPlans)
          SubscriptionScreen(
            api: widget.api,
            embedded: true,
            onUseAccess: () => _goToTab(0),
          )
        else
          const SizedBox.shrink(),
      ],
    );

    return Scaffold(
      backgroundColor: Theme.of(context).scaffoldBackgroundColor,
      body: wide
          ? Row(
              children: [
                AppSideRail(currentIndex: _index, onTap: _goToTab),
                VerticalDivider(
                  width: 1,
                  thickness: 1,
                  color: Colors.white.withOpacity(0.06),
                ),
                Expanded(child: stack),
              ],
            )
          : stack,
      bottomNavigationBar: wide
          ? null
          : AppBottomNav(
              currentIndex: _index,
              onTap: _goToTab,
            ),
    );
  }
}
