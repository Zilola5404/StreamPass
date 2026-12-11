import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:streampass/widgets/app_bottom_nav.dart';

void main() {
  for (final wide in [false, true]) {
    testWidgets('Navigation announces its selected tab, wide=$wide',
        (tester) async {
      var index = 0;
      await tester.pumpWidget(MaterialApp(
        home: StatefulBuilder(builder: (context, setState) {
          void selectTab(int value) => setState(() => index = value);
          return Scaffold(
            body: wide
                ? AppSideRail(currentIndex: index, onTap: selectTab)
                : null,
            bottomNavigationBar: wide
                ? null
                : AppBottomNav(currentIndex: index, onTap: selectTab),
          );
        }),
      ));

      final tariff = find.bySemanticsLabel('Тарифы');
      expect(tariff, findsOneWidget);
      expect(
          tester.getSemantics(tariff),
          matchesSemantics(
              label: 'Тарифы',
              isButton: true,
              hasSelectedState: true,
              hasTapAction: true));
      await tester.tap(tariff);
      await tester.pump();
      expect(
          tester.getSemantics(tariff),
          matchesSemantics(
              label: 'Тарифы',
              isButton: true,
              hasSelectedState: true,
              isSelected: true,
              hasTapAction: true));
    });
  }
}
