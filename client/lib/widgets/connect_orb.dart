import 'dart:io' show Platform;
import 'package:flutter/material.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_inappwebview/flutter_inappwebview.dart';

enum ConnState { disconnected, connecting, connected, disconnecting, error }

class ConnectOrb extends StatelessWidget {
  final ConnState state;
  final String label;
  final String subtitle;
  final VoidCallback onTap;

  const ConnectOrb({
    super.key,
    required this.state,
    required this.label,
    required this.subtitle,
    required this.onTap,
  });

  @override
  Widget build(BuildContext context) {
    final action = switch (state) {
      ConnState.connected => 'Отключить',
      ConnState.connecting => 'Отмена',
      ConnState.disconnecting => 'Отключение',
      _ => 'Включить ускорение',
    };
    final artwork = SizedBox(height: 230, child: _ArrowScene(state: state));
    return LayoutBuilder(builder: (context, constraints) {
      final wide = constraints.maxWidth >= 620;
      final controls = Column(
        crossAxisAlignment:
            wide ? CrossAxisAlignment.start : CrossAxisAlignment.center,
        children: [
          Text(
            'Ускорение трафика',
            textAlign: wide ? TextAlign.start : TextAlign.center,
            style: Theme.of(context)
                .textTheme
                .headlineMedium
                ?.copyWith(fontWeight: FontWeight.w800),
          ),
          const SizedBox(height: 14),
          ...[
            Semantics(
              liveRegion: true,
              child: DecoratedBox(
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(30),
                  color: Theme.of(context).colorScheme.surface,
                  border: Border.all(
                      color: Theme.of(context)
                          .colorScheme
                          .outline
                          .withOpacity(.32)),
                ),
                child: Padding(
                  padding:
                      const EdgeInsets.symmetric(horizontal: 15, vertical: 9),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Icon(Icons.circle,
                          size: 9,
                          color: switch (state) {
                            ConnState.connected => const Color(0xFF35F0A6),
                            ConnState.connecting => const Color(0xFFFF5A1F),
                            _ => Theme.of(context).colorScheme.onSurfaceVariant,
                          }),
                      const SizedBox(width: 10),
                      Flexible(
                          child: Text(switch (state) {
                        ConnState.connected => 'Ускорение включено',
                        ConnState.connecting => 'Подключение…',
                        ConnState.disconnecting => 'Отключение…',
                        ConnState.disconnected => 'Ускорение выключено',
                        ConnState.error => label,
                      }, style: Theme.of(context).textTheme.labelLarge)),
                    ],
                  ),
                ),
              ),
            ),
            if (subtitle.isNotEmpty) ...[
              const SizedBox(height: 6),
              Text(subtitle, style: Theme.of(context).textTheme.bodyMedium),
            ],
            const SizedBox(height: 12),
          ],
          SizedBox(
            width: double.infinity,
            child: AnimatedContainer(
              duration: MediaQuery.disableAnimationsOf(context)
                  ? Duration.zero
                  : const Duration(milliseconds: 600),
              curve: Curves.easeInOutCubic,
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(14),
                boxShadow: [
                  BoxShadow(
                    color: state == ConnState.connected
                        ? const Color(0x5035F0A6)
                        : state == ConnState.disconnecting
                            ? Colors.transparent
                            : const Color(0x45FF5A1F),
                    blurRadius: 19,
                    spreadRadius: -7,
                    offset: const Offset(0, 8),
                  ),
                ],
                gradient: LinearGradient(
                  begin: Alignment.centerLeft,
                  end: Alignment.centerRight,
                  colors: switch (state) {
                    ConnState.connected => const [
                        Color(0xFF30AC6B),
                        Color(0xFF46DF91),
                        Color(0xFF40CE85)
                      ],
                    ConnState.disconnecting => const [
                        Color(0xFF343436),
                        Color(0xFF454547),
                        Color(0xFF343436)
                      ],
                    _ => const [
                        Color(0xFFFF4A0D),
                        Color(0xFFFF8A3D),
                        Color(0xFFFF4A0D)
                      ],
                  },
                ),
              ),
              child: ElevatedButton(
                onPressed: state == ConnState.disconnecting ? null : onTap,
                style: ElevatedButton.styleFrom(
                  backgroundColor: Colors.transparent,
                  disabledBackgroundColor: Colors.transparent,
                  foregroundColor: const Color(0xFF19120D),
                  disabledForegroundColor: const Color(0xFFF6F2EE),
                  shadowColor: Colors.transparent,
                  minimumSize: const Size(0, 52),
                  shape: RoundedRectangleBorder(
                      borderRadius: BorderRadius.circular(14)),
                ),
                child: Text(action, textAlign: TextAlign.center),
              ),
            ),
          ),
        ],
      );
      if (wide) {
        return Row(children: [
          Expanded(child: controls),
          const SizedBox(width: 32),
          Expanded(child: artwork),
        ]);
      }
      return Column(children: [artwork, const SizedBox(height: 12), controls]);
    });
  }
}

class _ArrowScene extends StatefulWidget {
  const _ArrowScene({required this.state});
  final ConnState state;

  @override
  State<_ArrowScene> createState() => _ArrowSceneState();
}

class _ArrowSceneState extends State<_ArrowScene> {
  InAppWebViewController? controller;
  bool sceneReady = false;
  bool reduced = false;
  bool active = true;

  void sync() {
    controller?.evaluateJavascript(
        source:
            "window.setArrowState?.('${widget.state.name}', $reduced, $active)");
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    reduced = MediaQuery.disableAnimationsOf(context);
    active = TickerMode.of(context);
    sync();
  }

  @override
  void didUpdateWidget(_ArrowScene oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.state != widget.state) sync();
  }

  @override
  Widget build(BuildContext context) {
    if (InAppWebViewPlatform.instance == null ||
        ![TargetPlatform.android, TargetPlatform.windows]
            .contains(defaultTargetPlatform)) {
      return Image.asset('assets/razgon/logo.webp', excludeFromSemantics: true);
    }
    final windows = !kIsWeb && defaultTargetPlatform == TargetPlatform.windows;
    const asset = 'assets/razgon/arrow.html';
    final url = windows
        ? Uri.file(Platform.resolvedExecutable, windows: true)
            .resolve('data/flutter_assets/$asset')
        : null;
    return ExcludeSemantics(
      child: IgnorePointer(
        child: Stack(fit: StackFit.expand, children: [
          InAppWebView(
            initialFile: windows ? null : asset,
            initialUrlRequest:
                url == null ? null : URLRequest(url: WebUri(url.toString())),
            initialSettings: InAppWebViewSettings(transparentBackground: true),
            onLoadStop: (view, _) async {
              if (!mounted) return;
              controller = view;
              for (var attempt = 0; attempt < 25 && mounted; attempt++) {
                final ready = await view.evaluateJavascript(
                  source: "window.isArrowReady?.() === true",
                );
                if (!mounted || controller != view) return;
                if (ready == true) {
                  setState(() => sceneReady = true);
                  sync();
                  return;
                }
                await Future<void>.delayed(const Duration(milliseconds: 120));
              }
            },
          ),
          if (!sceneReady)
            ColoredBox(
              color: Theme.of(context).scaffoldBackgroundColor,
              child:
                  Image.asset('assets/razgon/logo.webp', fit: BoxFit.contain),
            ),
        ]),
      ),
    );
  }
}
