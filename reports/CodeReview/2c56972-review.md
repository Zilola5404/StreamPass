# Code Review — commit `2c56972`

> **Задача:** нет присвоенного BL-ID (см. P2-9 ниже) — коммит называется
> «Fix VPN connect flow, startup crashes, and add connect diagnostics»
> **Дата ревью:** 2026-08-04
> **Ревьюер:** Principal Engineer (независимое code review)
> **Диапазон:** diff `2c56972` (37 файлов, +1598/-117) относительно `5aebcbf`
> **Изучено:** `docs/00_ProjectRules.md`, `02_TZ.md`, `03_CurrentState.md`,
> `07_Architecture.md`, `08_API.md`, `09_Database.md`, `14_AIContext.md`,
> `15_DefinitionOfDone.md`, `16_AI_HANDOFF.md`, `21_CodingStandards.md`,
> `22_NamingConvention.md`, `99_ProjectDashboard.md`, `ai/CurrentTask.md`,
> `ai/LastSession.md`, `reports/CodeReview/BL-001-analysis.md`

Примечание об окружении: в этом окружении недоступен Go/Flutter toolchain
(`go`, `flutter` не установлены, сеть ограничена allowlist без
`golang.org`/`storage.googleapis.com`), поэтому `go build ./...`,
`go vet ./...`, `go test ./...`, `flutter analyze`, `flutter test` **не
были выполнены** мной физически — ревью основано на статическом чтении
diff и связанных файлов целиком. Это ограничение стоит закрыть через
CI (см. `docs/03_CurrentState.md`: GitHub Actions всё ещё ❌).

---

# Итог

**NEEDS FIX**

---

# Общая оценка

**52 / 100**

---

# Найдено

## P0

**P0-1. Секреты relay закоммичены в открытом виде + отключена проверка TLS-сертификата (`insecure=1`)**

В этом же коммите в репозиторий добавлены/обновлены:

- `docs/RelayServers.md`
- `scripts/CollectConnectLogs.ps1`

Оба файла содержат буквально:

```
hysteria2://[REDACTED RELAY CREDENTIAL]@212.43.156.33:443/?obfs=salamander&obfs-password=[REDACTED LEGACY RELAY CREDENTIAL]&insecure=1
```

Это реальный auth-пароль (`[REDACTED RELAY CREDENTIAL]`) и obfs-пароль
(`[REDACTED LEGACY RELAY CREDENTIAL]`) от боевого/тестового relay, закоммиченные
в текст документации и в PowerShell-скрипт. Прямое нарушение
`docs/00_ProjectRules.md` §5 («Не коммитить: .env, секреты...») и §8
(«Хранить секреты в коде... только `${ENV}`»), а также
`docs/15_DefinitionOfDone.md` п.1 («Нет hardcoded secrets»).

Отдельно — `insecure=1` отключает проверку TLS-сертификата relay по
умолчанию в примере/скрипте, что прямо противоречит ТЗ §17
(«TLS 1.3» обязательна) и открывает MITM-риск, если этот пример будет
скопирован в продовый конфиг клиента (а `RelayServers.md` — ровно то
место, откуда это будут копировать).

**Что сделать:** убрать секреты из docs/скриптов, заменить на
плейсхолдеры (`<AUTH_PASSWORD>`, `<OBFS_PASSWORD>`), подтянуть их из
`${ENV}`/секрет-хранилища в скрипте; ротировать оба пароля, т.к. они
уже находятся в истории git. Убрать `insecure=1` из примеров или явно
пометить «только для локального test-relay с self-signed сертификатом,
не использовать в проде».

---

## P1

**P1-1. Регрессия: `pingMs` всегда 0 на новом (основном) пути подключения**

`client/go_core/mobile/tunnel.go`:

- В `PrepareRelay()` время хендшейка меряется, но выбрасывается:
  `start := time.Now(); ...; _ = time.Since(start)` — результат нигде
  не сохраняется (ни в `tunnelRuntime`, ни в возвращаемом значении).
- В `runTunnel()` переменная `pingMs` объявлена `var pingMs int` (=0) и
  устанавливается только в `else`-ветке (fallback без `PrepareRelay`).
  Когда используется `prepared`-сессия (а это теперь **основной** путь
  — Kotlin вызывает `prepareRelay()` затем `startTunnel()` при каждом
  Connect), `pingMs` остаётся 0 и уходит в `cb.OnConnected(relayLabel,
  pingMs)`.

Итог: после этого фикса поле "Ping" в UI (`_DiagRow('RTT', ...)`,
экран Home) будет показывать `0 ms` при каждом успешном подключении —
регресс относительно ТЗ §20 (`Ping 68 ms` в макете) и относительно
предыдущего поведения, где ping реально измерялся.

**Что сделать:** сохранять измеренное время хендшейка в `prepared
*tunnelRuntime` (добавить поле `pingMs`) и передавать его в
`cb.OnConnected` также и в ветке `relaySession != nil`.

**P1-2. Новая ключевая логика не покрыта unit-тестами, которые реально гоняются**

Единственный новый Go-тест на `PrepareRelay`/`StartTunnel`
(`client/go_core/mobile/tunnel_test.go`) — интеграционный, помечен
`t.Skip(...)`, если не задан `STREAMPASS_RELAY_URI`. Без реального
relay (что верно для CI и для большинства локальных запусков) он не
выполняется вообще. Значит:

- Переключение состояния `prepared` → `active` (мьютекс, обнуление
  `prepared` в `runTunnel`, поведение `StopTunnel()` при наличии
  `prepared`) не покрыто.
- Регрессия P1-1 не была бы поймана даже при наличии тестов на CI,
  т.к. сам тест её не проверяет (`t.Fatalf` только на ошибку, не на
  `pingMs`).

Нарушение `docs/15_DefinitionOfDone.md` п.2 («Новая бизнес-логика
покрыта unit-тестами»). Нужен как минимум unit-тест с фейковым/мок
`client.Client`, не требующий реальной сети, который проверяет:
handoff `prepared → active`, обнуление `prepared` после
`runTunnel`, и что `pingMs`/`mtu`/`relayLabel` корректно
прокидываются в обеих ветках.

**P1-3. Диагностический экран расширен за пределы задокументированного telemetry-контракта, без обновления документации**

До этого коммита `diagnostics_screen.dart` содержал явный
doc-комментарий:

```dart
/// Shows exactly the telemetry categories allowed by ТЗ §14:
/// RTT, Packet Loss, Relay, client version, OS, connection time, error code.
/// Deliberately does NOT show and never will show: site history,
/// traffic content, URLs, or personal data — matching the "Не собирать" list.
```

Этот комментарий удалён и заменён на нейтральный
«Connection diagnostics: live status + step-by-step connect log.».
Экран теперь показывает и позволяет **скопировать в буфer обмена**
(`_copyLogs` → `Clipboard.setData`) произвольный лог событий
(`ConnectionLog` + `ConnectLogger.kt` на Android), включающий: relay
ID, relay host/port, HTTP-статусы `/refresh`, тексты auth-ошибок,
`configScheme`, stack-trace сообщения (`t.message`) и т.д. — то есть
существенно больше, чем перечисленный в ТЗ §14 и в предыдущем
комментарии список разрешённых полей.

Формально это не «история сайтов» и не трафик пользователя, но это
прямое расширение зафиксированного ранее в коде гаранта («Deliberately
does NOT show... and never will show») без:
- записи в `docs/11_Decisions.md` (ADR — п.4 `docs/00_ProjectRules.md`
  требует ADR на архитектурные решения),
- обновления `docs/28_SecurityChecklist.md` / `docs/14_AIContext.md`,
  которые должны отражать реальный scope телеметрии/диагностики.

**Что сделать:** либо вернуть явную фильтрацию полей на diagnostics-
экране до утверждённого списка (§14), либо сознательно расширить
контракт через ADR + обновление security checklist, зафиксировав, что
именно попадает в экспортируемый (via clipboard) лог и почему это
приемлемо (это лог, создаваемый и читаемый только на устройстве
пользователя по его действию — не то же самое, что «Не собирать» из
ТЗ, но должно быть явно проговорено, а не молча выпилено из кода).

**P1-4. Документация не обновлена согласно собственному DoD/Project Rules проекта**

Коммит трогает backend (`auth/refresh.go`, роутер), Kotlin (VPN
lifecycle), Dart (auth, api, diagnostics), go_core (tunnel handoff) —
т.е. затрагивает Auth API, архитектуру клиентского VPN-flow и client
version (`0.1.0` → `0.1.1+4`). При этом **не обновлены**:

- `docs/10_Progress.md` — нет записи о задаче (последняя запись — про
  `50e9e15`/уборку build artifacts).
- `docs/17_CHANGELOG.md` — последняя секция всё ещё `[0.1.0]`, хотя
  `pubspec.yaml` уже `0.1.1+4`.
- `docs/04_Backlog.md` — нет BL-тикета на этот объём работы; `BL-003`
  уже помечен `Done` раньше, `BL-005` (следующая задача) всё ещё
  `Open`/`TODO` без изменений.
- `ai/LastSession.md`, `ai/CurrentTask.md` — не отражают этот коммит;
  `CurrentTask.md` по-прежнему описывает BL-005 как активную задачу.
- `docs/08_API.md` — новый эндпоинт `POST /refresh` не задокументирован
  (см. п.9 таблицы в `00_ProjectRules.md`: «Новый API endpoint →
  `docs/08_API.md`»).

Прямое нарушение `docs/00_ProjectRules.md` §3.5, §9 и
`docs/15_DefinitionOfDone.md` раздела 3 «Документация обновлена».

---

## P2

**P2-1. «Один commit = одна задача» нарушено**

Один коммит объединяет минимум 4 разных по сути изменения:
1. prepare-before-TUN фикс в go_core/Kotlin,
2. hardening жизненного цикла `StreamPassVpnService` (`onDestroy`,
   `releaseResources` vs `tearDown`),
3. новая backend-фича `POST /refresh` + её клиентская интеграция
   (retry-on-401 в `streampass_api.dart`),
4. новая подсистема connect-логирования/диагностики (Kotlin
   `ConnectLogger`/`DiagnosticsChannel` + Dart `ConnectionLog`/
   `NativeConnectLog`).

Это усложняет ревью, атомарный revert и биссект при регрессиях
(например, P1-1 придётся откатывать вместе с остальными тремя
несвязанными изменениями). Рекомендация на будущее — дробить на
отдельные PR/коммиты per `docs/00_ProjectRules.md` §2.5.

**P2-2. Нет защиты от параллельных refresh-запросов**

`AuthService.ensureValidSession()` / `refreshSession()`
(`client/lib/services/auth_service.dart`) не имеют guard против
одновременного вызова из нескольких параллельных API-запросов около
момента истечения токена — каждый вызовет свой `POST /refresh`.
Эндпоинт висит под `strictLimiter` (`router.go`), так что при
нескольких почти одновременных запросах в момент истечения токена
возможен locally-triggered 429, который затем может быть
интерпретирован как `SessionExpiredException` и привести к
неожиданному logout пользователя. Стоит завести один shared
`Future<bool>?` in-flight refresh и переиспользовать его.

**P2-3. Дублирование эвристики "token expired" в двух местах на разных языках**

- `streampass_api.dart._isAuthExpired()` матчит по подстрокам
  `'token expired'`, `'missing bearer'`, кодам `TOKEN_EXPIRED`,
  `UNAUTHORIZED` в ответе backend.
- `home_screen.dart._handleVpnEvent()` отдельно матчит
  `'token expired'` / `'AUTH_TOKEN_EXPIRED'` в тексте ошибки от
  **нативного VPN-слоя** (другой источник, другой формат).

Две независимые, хрупкие эвристики на одно и то же понятие — при
изменении текста ошибки на бэкенде или в Kotlin-коде одна из них
молча перестанет срабатывать. Рекомендуется завести общий
error-code enum/константу, синхронизированную с `shared/errors`
кодами на бэкенде, а не матчить по подстрокам сообщений.

**P2-4. Токены по-прежнему хранятся в `SharedPreferences` в открытом виде**

Не новая проблема этого diff, но этот коммит добавляет третье поле
(`sp_access_expires_at`) в тот же plaintext-хранилище и был бы
логичным поводом поднять вопрос (соотносится с открытым Q-012 в
`ai/OpenQuestions.md` про шифрование `connection_config` at rest —
для клиентских токенов аналогичного открытого вопроса в
`OpenQuestions.md` нет, стоит завести).

**P2-5. `ConnectionLog._entries.removeAt(0)` — O(n) на каждой записи после достижения cap**

`client/lib/services/connection_log.dart`: `while (_entries.length >
maxEntries) { _entries.removeAt(0); }` при `maxEntries = 200` —
не критично на таком размере, но не идиоматично; лучше
`dart:collection` `Queue` или циклический буфер, если `maxEntries`
когда-нибудь вырастет.

---

## P3

**P3-1.** `BootReceiver.kt`: поведение при `autostart && autoConnect` теперь
фактически no-op (только запись в `ConnectLogger`) до запуска
приложения — само по себе это правильный фикс (раньше вызывался
`start(context, null)`, что могло падать/зацикливаться), но
пользовательская настройка «Автозапуск» + «Автоподключение» теперь не
делает того, что подсказывает её название, пока приложение не открыто
вручную. Стоит отразить это в copy экрана настроек или в
`docs/18_KnownLimitations.md`.

**P3-2.** В `StreamPassVpnService.start()` и `TunnelBridge` логирование
местами дублируется — одновременно `Log.i/Log.e` (logcat) и
`ConnectLogger.log(...)` (тот же текст, второй раз). Не ошибка, но
можно объединить в один вызов-обёртку, чтобы не разъезжались форматы.

---

# Что сделано хорошо

- **Причина исходного бага понятна и фикс архитектурно верный**:
  идея разделить `PrepareRelay` (хендшейк до поднятия TUN) и
  `StartTunnel` (attach TUN к уже установленной сессии) — правильное
  решение race between QUIC handshake и default route через TUN.
  Комментарии в коде объясняют «почему», как и требует
  `docs/21_CodingStandards.md` («Comments explain *why*, not *what*»).
- **`onDestroy` больше не вызывает `stopSelf()`** — исправлен реальный
  краш при пересборке/обновлении APK, зафиксирован явным комментарием.
- **Backend `RefreshUseCase`** сделан аккуратно в рамках Clean
  Architecture: константного нарушения слоёв нет, DI через конструктор
  в `main.go`, ошибки через `shared/errors` с корректными кодами,
  валидация `refresh_token` на входе, проверка сессии через
  `sessions.IsValid` перед выдачей нового access token — соответствует
  `docs/21_CodingStandards.md`.
- **`VpnChannel.connect()`**: изменение контракта (`bool` → бросает
  `VpnConnectException`) — breaking change, но единственный
  production call-site (`home_screen.dart`) корректно обновлён и
  обёрнут в `try/catch`; тестовый call-site тоже актуализирован.
- **Явная защита от пустого/некорректного `connectionConfig`**
  (`establishTunnel()` проверяет `hysteria2://`/`hy2://` префикс до
  попытки подключения) — понятная fail-fast проверка с internal-
  логированием.
- Добавлены тесты на новую бизнес-логику Dart-слоя (`connection_log`,
  `connect_flow_log`, `app_startup`, `home_screen_startup`,
  `auth_service`) — покрывают критичные для UX сценарии (пустой
  конфиг, сессия истекла на старте и т.д.), даже если Go-сторона
  недопокрыта (см. P1-2).
- Логирование в `ConnectLogger`/`TunnelBridge` **осознанно не пишет**
  содержимое `connectionConfig` (только `configLen`/`configScheme`) —
  видно, что про утечку самого секрета (auth-строки relay) в логах на
  устройстве думали, что делает P0-1 (секрет в docs/scripts, не в
  runtime-логах) тем более обидным на этом фоне.

---

# Что необходимо исправить

1. Убрать закоммиченные секреты и `insecure=1` из
   `docs/RelayServers.md` / `scripts/CollectConnectLogs.ps1`, заменить
   на плейсхолдеры/`${ENV}`, ротировать пароли (P0-1).
2. Исправить `pingMs`, теряющийся на prepare-first пути подключения в
   `tunnel.go` (P1-1).
3. Добавить не-интеграционный unit-тест на handoff
   `prepared`→`active` в `tunnel.go`, не зависящий от живого relay
   (P1-2).
4. Явно решить вопрос со scope диагностического лога: либо
   отфильтровать до §14-списка, либо провести через ADR + обновить
   `docs/28_SecurityChecklist.md`/`14_AIContext.md` (P1-3).
5. Обновить `docs/10_Progress.md`, `docs/17_CHANGELOG.md`,
   `docs/04_Backlog.md` (завести BL-тикет задним числом или сослаться
   на существующий), `ai/LastSession.md`, `ai/CurrentTask.md`,
   `docs/08_API.md` (описать `POST /refresh`) (P1-4).

---

# Возможные риски

- **Пользователь увидит "Ping 0 ms" на каждом подключении** — не
  ломает функциональность, но подрывает доверие к UI/продукту
  («StreamPass автоматически выбирает наиболее надёжный маршрут» —
  а метрика этого маршрута показывает 0).
- **Утечка секретов из git-истории**: даже после ротации паролей сам
  факт, что `insecure=1` фигурирует как «рабочий» пример в
  документации, рискует быть скопирован в реальный клиентский конфиг
  разработчиком, который торопится — тогда TLS-проверка окажется
  отключена в проде.
- **Молчаливая деградация auto-connect на boot** (P3-1) может быть
  воспринята как баг репортами от бета-тестеров, если не
  задокументирована.

---

# Влияние на архитектуру

Незначительное и в целом позитивное: разделение `PrepareRelay` /
`StartTunnel` — обоснованное усложнение состояния `tunnelRuntime`
(добавлено поле `prepared` рядом с `active`), не нарушает существующие
границы слоёв (`mobile` package остаётся тонким мостом, бизнес-логика
хендшейка не просочилась в Kotlin). Backend: `RefreshUseCase`
аккуратно встроен в существующую `auth.Service` фасад-структуру,
Clean Architecture не нарушена. Diagnostics-подсистема
(`ConnectLogger`/`ConnectionLog`) — новый cross-cutting компонент на
клиенте, который стоило бы явно упомянуть в `docs/07_Architecture.md`
(сейчас не упомянут).

---

# Влияние на производительность

Незначительное. `ConnectionLog` — in-memory ring buffer на 200
записей с O(n) trim (P2-5) — не критично на этом объёме.
`ConnectLogger.kt` на Android дописывает файл на каждое событие
подключения (append + периодический trim при превышении 256KB) —
приемлемо для append-only diagnostic log такого объёма событий
(десятки строк на один connect-цикл), но стоит следить, чтобы частый
retry (см. P2-2) не привёл к чрезмерному I/O при плохой сети.

---

# Влияние на безопасность

Существенное из-за P0-1 (реальные секреты + `insecure=1` в репозитории)
и заметное из-за P1-3 (расширение диагностического лога без
пересмотра security-документации). Сам механизм refresh-токена на
бэкенде реализован корректно (валидация сессии, короткоживущий access
token, revocation через `sessions.IsValid`). Rate limiting на
`/refresh` подключён (`strictLimiter`), что хорошо, но см. P2-2 про
риск self-inflicted 429 из-за отсутствия client-side дедупликации
конкурентных refresh-запросов.

---

# Документация

**Нужно обновить, да.** Список конкретных файлов — см. P1-4 и раздел
«Что необходимо исправить» (пп. 5), плюс:

- `docs/07_Architecture.md` — добавить упоминание
  `ConnectLogger`/`ConnectionLog` как компонента client diagnostics.
- `docs/28_SecurityChecklist.md` — зафиксировать (или ограничить)
  состав данных, попадающих в экспортируемый connect-log.
- `docs/11_Decisions.md` — ADR на решение "prepare relay before TUN"
  (архитектурное решение уровня transport reliability, подпадает под
  правило §4.1 `00_ProjectRules.md`).

---

# Вердикт

**Можно ли передавать задачу в QA? Нет.**

**Причина:** закоммиченные в открытом виде секреты relay и отключённая
проверка TLS-сертификата в примере/скрипте (P0-1) блокируют передачу
в QA сами по себе — это должно быть исправлено (и секреты
ротированы) до какого-либо дальнейшего движения задачи, вне
зависимости от остального. Дополнительно требуется закрыть P1-1
(регрессия ping) и P1-4 (документация), прежде чем задачу можно будет
считать соответствующей `docs/15_DefinitionOfDone.md`.
