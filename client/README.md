# StreamPass Client (Flutter / Android)

Android-клиент StreamPass: UI на Flutter, туннель в Go (`go_core`) через gomobile AAR.

## Сборка APK (лёгкий arm64)

```bash
flutter pub get
flutter build apk --release --target-platform android-arm64
```

Файл: `build/app/outputs/flutter-apk/app-release.apk` (~18 MB).

## Go core (AAR)

При сборке APK Gradle собирает Go-ядро из исходников с Go из `go_core/go.mod` и Android NDK `28.2.13676358`. Нужны Go в `PATH`, JDK 17 или совместимая версия и установленный NDK. AAR находится в `build/app/generated/streampass-core/`. GitHub Actions сохраняет его в артефактах сборки.

См. также `go_core/README.md`.

## Release signing (BL-013)

1. Скопируйте `android/key.properties.example` → `android/key.properties`
2. Создайте keystore:
   ```bash
   keytool -genkey -v -keystore android/upload-keystore.jks -keyalg RSA -keysize 2048 -validity 10000 -alias streampass
   ```
3. Заполните пароли в `key.properties` (файл в `.gitignore`)
4. `flutter build apk --release` подписывает APK настроенным ключом. Если файла или реквизитов нет, сборка завершается ошибкой. Для локальной проверки используйте `flutter build apk --debug`.

## Основные экраны

Home (connect), servers, subscription, settings / exclusions, diagnostics, statistics.

API base задаётся в приложении (prod: `https://194-150-220-106.nip.io/api/v1`).
