import 'package:flutter/material.dart';

class AppColors {
  static const bg = Color(0xFF181819);
  static const surface = Color(0xFF232324);
  static const surfaceAlt = Color(0xFF2E2E30);
  static const accent = Color(0xFFFF5A1F);
  static const blue = Color(0xFF6D9BCB);
  static const violet = Color(0xFF747EA2);
  static const magenta = Color(0xFFA88CA3);
  static const green = Color(0xFF7DDBB3);
  static const amber = Color(0xFFFFC475);
  static const danger = Color(0xFFFF8B92);
  static const textPrimary = Color(0xFFF6F2EE);
  static const textSecondary = Color(0xFFBDB8B4);

  static const orbGradient = LinearGradient(
    begin: Alignment.topLeft,
    end: Alignment.bottomRight,
    colors: [accent, Color(0xFFDA510C), Color(0xFF792700)],
  );
}

ThemeData buildAppTheme() => _buildTheme(Brightness.dark);

ThemeData buildLightAppTheme() => _buildTheme(Brightness.light);

ThemeData _buildTheme(Brightness brightness) {
  final dark = brightness == Brightness.dark;
  final background = dark ? AppColors.bg : const Color(0xFFF6F2EE);
  final surface = dark ? AppColors.surface : const Color(0xFFFFFCF7);
  final foreground = dark ? AppColors.textPrimary : const Color(0xFF211D19);
  final muted = dark ? AppColors.textSecondary : const Color(0xFF59544E);
  final primary = dark ? AppColors.accent : const Color(0xFFAD3C08);
  final onPrimary = dark ? AppColors.bg : Colors.white;
  final outline = dark ? const Color(0xFF9196A2) : const Color(0xFF756C60);
  final scheme = ColorScheme.fromSeed(
    seedColor: AppColors.accent,
    brightness: brightness,
  ).copyWith(
    primary: primary,
    onPrimary: onPrimary,
    surface: surface,
    onSurface: foreground,
    onSurfaceVariant: muted,
    outline: outline,
    error: dark ? AppColors.danger : const Color(0xFF9C2838),
  );

  final base = ThemeData(colorScheme: scheme, fontFamily: 'Manrope');
  final text =
      base.textTheme.apply(bodyColor: foreground, displayColor: foreground);
  final fieldShape = OutlineInputBorder(
    borderRadius: BorderRadius.circular(14),
    borderSide: BorderSide(color: outline),
  );
  final actionShape = RoundedRectangleBorder(
    borderRadius: BorderRadius.circular(14),
  );
  return base.copyWith(
    scaffoldBackgroundColor: background,
    appBarTheme: AppBarTheme(
      backgroundColor: background,
      foregroundColor: foreground,
      elevation: 0,
      scrolledUnderElevation: 0,
      surfaceTintColor: Colors.transparent,
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: surface,
      contentPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 14),
      border: fieldShape,
      enabledBorder: fieldShape,
      focusedBorder: fieldShape.copyWith(
        borderSide: BorderSide(color: primary, width: 2),
      ),
      hintStyle: TextStyle(color: muted),
    ),
    elevatedButtonTheme: ElevatedButtonThemeData(
      style: ElevatedButton.styleFrom(
        backgroundColor: primary,
        foregroundColor: onPrimary,
        padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 16),
        elevation: 0,
        shape: actionShape,
        textStyle: const TextStyle(fontSize: 16, fontWeight: FontWeight.w700),
      ),
    ),
    textTheme: text.copyWith(
      displayLarge: text.displayLarge
          ?.copyWith(fontSize: 40, fontWeight: FontWeight.w800),
      headlineSmall: text.headlineSmall
          ?.copyWith(fontSize: 26, fontWeight: FontWeight.w700),
      titleMedium:
          text.titleMedium?.copyWith(fontSize: 18, fontWeight: FontWeight.w700),
      bodyMedium:
          text.bodyMedium?.copyWith(fontSize: 14, height: 1.45, color: muted),
      bodySmall:
          text.bodySmall?.copyWith(fontSize: 13, height: 1.4, color: muted),
    ),
  );
}

ThemeMode themeModeFromSetting(String mode) {
  switch (mode) {
    case 'light':
      return ThemeMode.light;
    case 'system':
      return ThemeMode.system;
    case 'dark':
    default:
      return ThemeMode.dark;
  }
}
