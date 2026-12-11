# StreamPass — Business Analysis & Functional Specification Audit

> Версия: 1.0  
> Дата среза: 2026-12-12  
> Проверенная ветка: main  
> Проверенный commit: 105b88f28eec40c37eb0a32dd288b4a475606fc6  
> Метод: анализ репозитория, исходного кода, API-маршрутов, миграций, тестов, документации и открытых P0 Issues.  
> Ограничение: документарный аудит не заменяет физическое E2E-тестирование Android/Windows и production payment verification.

## 1. Назначение и достоверность

Документ фиксирует фактический baseline StreamPass, функциональные сценарии, противоречия и критерии приёмки.

- **Подтверждено кодом** — соответствующие файлы, API routes, migrations или tests найдены в проверенной ветке.
- **Заявлено документацией** — описано в документах проекта, но не подтверждено независимым runtime-тестом.
- **Частично** — часть сценария существует, end-to-end результат не доказан.
- **Не подтверждено** — доказательств в доступных материалах нет.
- **Блокер** — открытая P0 проблема или обязательный критерий релиза не закрыт.

## 2. Executive summary

StreamPass — клиентский VPN с интеллектуальной маршрутизацией DIRECT/RELAY и общим Go backend. Основной пользовательский результат: подключение одной кнопкой, автоматическая маршрутизация назначений и восстановление соединения без ручной настройки.

Репозиторий содержит Go backend (Auth, Billing/Payments, Relay, Rules, Config, Exclusions, Telemetry, Diagnostics, Admin), Flutter client, Go network core, Hysteria2, TUN/Wintun adapters, PostgreSQL migrations, Redis sessions, Docker Compose, CI, monitoring и backup scripts.

В клиенте присутствуют экраны входа, восстановления пароля, Home, Statistics, Servers, Settings, Subscription, Profile, Diagnostics, Exclusions, App Bypass и About. В Admin присутствуют Health, Users, Audit, Relays, Rules и Config.

**Релизный вывод на дату среза: NO-GO для публичного MVP.** Открытые GitHub P0 Issues #1, #2, #4 и #5 затрагивают корректность DIRECT/RELAY data plane, стабильность после idle/sleep, запуск при недоступном backend/relay и общую production readiness. Успешный запуск приложения или Hysteria handshake не доказывает, что пользовательский интернет-трафик проходит корректно.

Платёжная часть требует одного утверждённого бизнес-решения: в коде присутствуют адаптеры нескольких провайдеров, а документы и открытая задача описывают разные целевые варианты. Наличие API/webhook не является доказательством production-ready оплаты.

## 3. Продуктовая область и границы

### 3.1 Подтверждённое назначение

1. Пользователь создаёт аккаунт и входит.
2. Получает доступ через trial/подписку по server-side entitlement.
3. Нажимает «Подключить».
4. Клиент получает relay и routing rules.
5. Для назначения выбирается DIRECT или RELAY по политике продукта.
6. Клиент подтверждает Traffic Ready, а не только факт создания туннеля.
7. Пользователь может выбрать регион/relay, настроить доменные исключения и Android app bypass, посмотреть статистику и диагностику.

### 3.2 Текущий платформенный scope

| Платформа | Состояние по репозиторию |
|---|---|
| Android | Основной клиентский MVP; открытые P0 требуют физической приёмки |
| Windows | Есть Flutter Desktop/Go core/Wintun код; требуется закрыть release validation и recovery |
| iOS | Реализация клиентского приложения не подтверждена; ранее отложена |
| macOS | Реализация клиентского приложения не подтверждена; ранее отложена |
| Web client | Полноценный пользовательский кабинет не обнаружен; Admin не является user portal |

**Рекомендуемый scope:** Android — основной MVP; Windows — отдельный release gate до закрытия E2E; iOS/macOS — roadmap, если Product Owner не утвердит иное.

### 3.3 За пределами подтверждённого MVP

Не считать обязательными без отдельного утверждения: Kubernetes, ML/AI routing, собственный транспорт, ASN/GeoIP routing, Multi-Hop, browser extension, Linux desktop и корпоративный multi-tenant кабинет.

## 4. Реестр противоречий и продуктовых решений

| ID | Противоречие / пробел | Влияние | Рекомендуемое решение |
|---|---|---|---|
| BA-001 | Исходное ТЗ перечисляет Windows, Android, macOS, iOS; текущие материалы подтверждают Android и незакрытую Windows-приёмку | Нельзя заявлять кроссплатформенный релиз | Разделить scope: Android release; Windows отдельный gate; iOS/macOS roadmap |
| BA-002 | Исходное ТЗ описывает ЮKassa; более поздние документы упоминают Telegram Stars/USDT и Platega | Неясно, какой checkout показывать пользователю | Утвердить provider, валюту, страны, возвраты и автопродление; не показывать неподключённые способы |
| BA-003 | Issue #5 описывает trial 72 часа и Platega CONFIRMED, а remediation report 2026-12-10 фиксирует решение оставить Telegram Stars | Несогласованное требование к оплате и entitlement | Сверить Issue #5 с решением владельца и кодом checkout; обновить Issue/PRD/FS |
| BA-004 | docs/03_CurrentState.md, docs/04_Backlog.md и docs/99_ProjectDashboard.md датированы августом и содержат устаревшие статусы | Неверная оценка готовности | Ввести единый Release Dashboard с датой, commit, evidence и владельцем |
| BA-005 | Issue #1 требует DIRECT по умолчанию для неизвестных назначений, тогда как старые ADR/docs содержат DefaultMode=RELAY | Риск некорректной маршрутизации | Не менять policy до решения Product Owner + Architect; затем синхронизировать код, docs и tests |
| BA-006 | Issue #1 запрещает UDP/443→DIRECT workaround и глобальный RELAY→DIRECT fallback; старые документы описывают иные режимы | Трафик может идти не по ожидаемому маршруту | Routing Policy — единый источник истины; transport layer не принимает продуктовых решений |
| BA-007 | «Лучший relay» описан как автоматический выбор, но traffic readiness не подтверждён физическими тестами | Можно выбрать relay с открытым портом, но нерабочим data path | Разделить availability, handshake и Traffic Ready |
| BA-008 | Referral есть в коде/migrations, хотя исходное ТЗ исключало referral из MVP | Раздувание MVP и неясные коммерческие условия | Считать referral post-MVP/опциональной функцией до утверждения правил и антифрода |
| BA-009 | Каталог регионов шире фактически доступных production relay | Пользователь может ожидать недоступные локации | Показывать только реально доступные healthy relay; каталог отделить от доступности |
| BA-010 | Domain DIRECT и Android App Bypass — разные механизмы | Пользователь может неверно понимать работу VPN | В UI/help объяснить различие: маршрут назначения против исключения приложения из VPNService |

## 5. Роли и доступ

| Роль | Возможности | Ограничения |
|---|---|---|
| Гость | Регистрация, вход, восстановление пароля, правовые документы | Нет защищённых API и VPN connect |
| Пользователь | Профиль, устройства, подписка, оплата, VPN, статистика, настройки, диагностика, исключения | Только собственные данные; entitlement проверяет backend |
| Admin Operator | Поиск пользователей, grant/revoke Premium, ban/unban, audit; relay/rules/config/health | Admin credential; изменяющие действия журналируются |
| System process | Health monitor, payment webhooks, notifications, backups | Только машинные credentials и разрешённые endpoints |

Полноценная RBAC-матрица Support/Billing/Network Operator/Super Admin не подтверждена. Для текущего MVP достаточно User и Admin Operator; не усложнять роли без реальной потребности.

## 6. Карта экранов клиента

| ID | Экран | Назначение | Основные элементы и действия |
|---|---|---|---|
| E00 | Splash / Session Bootstrap | Восстановить сессию | Индикатор загрузки; access/refresh check; переход E01/E02; конечное состояние ошибки без вечного spinner |
| E01 | Вход / Регистрация | Создать аккаунт или войти | Email, пароль, show/hide, «Войти», «Создать аккаунт», «Забыли пароль?», Terms/Privacy; ошибки |
| E01b | Восстановление пароля | Получить код и установить пароль | Email, код, новый пароль; «Отправить код», «Сбросить пароль», «Назад» |
| E02 | Главная / Home | Управлять VPN | Connect/Disconnect, connection state, active relay/region, ping/status, Auto Mode, subscription/error/update banners, переход к тарифам и серверам |
| E03 | Статистика | Показать локальную статистику | Online time, RTT/reconnects; пустое состояние; refresh; без URL и истории |
| E04 | Серверы / Регионы | Выбрать Auto или relay | Healthy relay list, регион, задержка, выбранный сервер; refresh/select; reconnect при смене активного relay |
| E05 | Настройки | Управлять приложением | Автозапуск, автоподключение, автовыбор; маршрутизация/исключения; диагностика; профиль; поддержка; appearance settings если доступны |
| E06 | Подписка | Посмотреть entitlement и приобрести план | Статус/срок, планы, checkout, история платежей, отмена, напоминания, referral если включён |
| E07 | Доменные исключения | Добавить домен в DIRECT overrides | Поле домена, список, add/remove, save/sync; ошибки формата/дубликата/сети |
| E08 | Приложения без VPN | Исключить Android package из VpnService | Поиск приложений, список/checkbox, save; предупреждение о reconnect; Android-only |
| E09 | Диагностика | Показать состояние и подготовить отчёт | VPN state, relay, RTT, version, connect log; copy/clear/send; dev-only параметры скрыты |
| E10 | Профиль | Управлять аккаунтом и устройствами | Email, дата регистрации, devices, revoke, change password, delete account с подтверждением |
| E11 | О приложении / Legal | Версия и документы | Version/build, Terms, Privacy, сведения о продукте; developer mode не показывать обычному пользователю |

### 6.1 Общие состояния экранов

Каждый экран, загружающий данные, должен иметь loading с конечным timeout, success, empty state с объяснением и действием, recoverable error с Retry, permission/entitlement state, защиту от повторного submit и сохранение введённых данных при временной сетевой ошибке, если это безопасно.

### 6.2 Обязательные тексты Home

| Внутреннее состояние | Пользовательский текст |
|---|---|
| DISCONNECTED | Подключить |
| CONNECTING | Подключение… |
| TRAFFIC_READY | Подключено |
| DISCONNECTING | Отключение… |
| API/relay unavailable | Сервер недоступен |
| Generic failure | Не удалось подключиться |

Не показывать пользователю SocketException, timeout, HTTP-код, Hysteria или TUN stack trace.

## 7. Поведение ключевых элементов

### E01 — Вход и регистрация

**Поля:** Email (обязательный, нормализуется); пароль (обязательный, политика должна совпадать UI/backend); referral code (необязательный, только если referral включён).

**Войти**
1. Проверить обязательность полей и формат email.
2. Заблокировать кнопку на время запроса.
3. Отправить credentials и device identity.
4. При успехе сохранить токены в защищённом хранилище и открыть E02.
5. При неверных данных показать нейтральное сообщение.
6. При сетевой ошибке сохранить email и предложить Retry.

**Создать аккаунт**
1. Валидировать email/пароль и юридическое согласие по утверждённой политике.
2. Отправить регистрацию; backend создаёт пользователя и выдаёт token pair через login.
3. Открыть E02 только после успешной выдачи токенов.
4. При конфликте email предложить войти/восстановить пароль.

**Забыли пароль:** открыть E01b; ответ не раскрывает существование email; одноразовый код имеет TTL и не используется повторно.

### E02 — Connect / Disconnect

**Предусловия:** пользователь авторизован; entitlement активен; backend доступен в пределах timeout; есть подходящий relay; OS permission предоставлено.

**Подключить**
1. Проверить entitlement на backend.
2. Получить актуальные relay/config/rules при необходимости.
3. Проверить relay availability.
4. Запросить OS VPN permission при необходимости.
5. Запустить platform tunnel adapter.
6. Установить relay session.
7. Проверить реальный user traffic path.
8. Только после Traffic Ready отобразить «Подключено».

При ошибке: очистить временные routes/sockets/TUN/session; вернуть сетевое состояние в безопасный режим; показать понятную ошибку; разрешить Retry; не создавать бесконечный retry loop.

**Отключить**
1. Перевести UI в Disconnecting.
2. Остановить tunnel и relay session.
3. Удалить созданные маршруты/ресурсы.
4. Подтвердить DISCONNECTED.
5. При ошибке очистки записать диагностику и не сообщать ложный успех.

**Auto Mode:** включает автоматический выбор relay; UI синхронизирован с persisted setting; при выключении используется выбранный доступный relay; не меняет routing policy DIRECT/RELAY.

### E04 — Выбор relay

**Обновить:** запросить relay list; unhealthy не предлагать как selectable; пустой список — «Серверы временно недоступны» + Retry.

**Выбрать:** сохранить выбор; при отключённом VPN обновить Home; при подключённом выполнить controlled reconnect; новый relay считается active только после Traffic Ready.

### E06 — Подписка и оплата

**Показать экран:** загрузить entitlement, планы и историю независимо; сбой истории не должен скрывать статус подписки; цены брать с backend.

**Создать заказ/оплату**
1. Проверить план и наличие незавершённого checkout.
2. Создать или возобновить order на backend.
3. Получить invoice/checkout link утверждённого provider.
4. Открыть внешний checkout.
5. При возврате обновить order/subscription через backend polling.
6. Доступ активировать только после server-side provider confirmation.
7. Pending/timeout показать как «Платёж обрабатывается» с Refresh.
8. При отказе сохранить историю и предложить повторить/выбрать разрешённый способ.

**Отмена:** запросить подтверждение; backend фиксирует отмену по утверждённой политике; показать реальный active_until. Отмена будущего продления не должна автоматически отзывать оплаченный период без согласованного refund policy.

**Блокирующее решение:** утвердить production provider, Stars/fiat, валюту, страны, возвраты, chargeback и auto-renewal. Текущие документы расходятся.

### E07 — Доменные исключения

Вводить домен, не URL. Нормализовать регистр и wildcard по утверждённому формату. Отклонять пустые значения, URL с path/query, некорректный домен и дубликат. Add/Remove обновляет локальный список и синхронизирует полную коллекцию. При ошибке показать «Не синхронизировано», сохранить локальное изменение и дать Retry. Приоритет overrides определяется утверждённой routing policy.

### E08 — App Bypass

Android-only. Показать установленные приложения и package name в диагностических деталях. Checkbox меняет выбор. «Готово» сохраняет список. Изменение применяется при следующем запуске VPN или controlled reconnect. Не путать с domain DIRECT.

### E09 — Диагностика

Показывать текущие состояния, relay и последние события. Copy/export не должен включать tokens, passwords, payment secrets, посещённые URL или payload трафика. Отправка необязательной диагностики учитывает consent. Ошибка отправки не блокирует просмотр/копирование.

### E10 — Профиль и устройства

Профиль показывает email и дату регистрации. Смена пароля требует current password и подтверждения нового на клиенте; backend валидирует повторно. Revoke device требует подтверждения; отзыв текущего устройства завершает сессию. Delete account требует повторного подтверждения, завершает сессии и выполняет retention/deletion policy.

## 8. Сквозные User Flow

### UF-01 Новый пользователь
Splash → E01 → регистрация → token pair → Home → загрузка entitlement → trial/покупка при необходимости → E02. Исключения: email занят, backend недоступен, ошибка выдачи токенов.

### UF-02 Возвращающийся пользователь
Splash → проверить access token → refresh rotation при истечении → профиль/entitlement → E02. Недействительный/отозванный refresh token → очистить локальную сессию → E01.

### UF-03 Connect
E02 → entitlement check → relay list/health → permission → tunnel start → handshake → traffic probe → Traffic Ready → Connected. Любая ошибка до Traffic Ready → cleanup → error/disconnected → Retry.

### UF-04 Потеря сети / idle / sleep
Traffic Ready → idle/network change/sleep → обнаружить stalled → controlled reconnect текущего relay → traffic probe → Traffic Ready. При неуспехе — следующий healthy relay по policy; ограничить попытки; затем безопасное отключение и понятная ошибка.

### UF-05 Оплата
E06 → выбор плана → create/resume order → provider checkout → server-side confirmation/webhook → entitlement update → возврат в приложение → refresh subscription → Connect allowed.

### UF-06 Управление устройствами
E10 → devices → выбрать устройство → confirm revoke → backend revoke → обновить список; revoke текущего устройства завершает сессию.

### UF-07 Удаление аккаунта
E10 → Delete account → предупреждение → второе подтверждение/reauth → DELETE /me → остановить VPN → очистить tokens/local state → E01.

### UF-08 Поддержка
E05/E09 → сформировать минимальный отчёт → preview/consent → copy/share/send → success/failure notice. При отказе отправки доступно копирование.

### UF-09 Admin user support
Admin login → Users → поиск email/ID → открыть пользователя → grant/revoke Premium или ban/unban → confirm/reason → audit event → обновить карточку.

### UF-10 Admin relay/config
Admin login → Relays/Rules/Config → загрузить данные → изменить → validate → confirm publish → сохранить новую версию → проверить результат. Ошибка не должна показывать новую конфигурацию как активную.

## 9. Бизнес-правила

1. Entitlement проверяет backend; UI не активирует доступ самостоятельно.
2. Connect доступен только при активном trial/subscription и пригодном relay.
3. Connected отображается только после подтверждения user data path.
4. DIRECT/RELAY определяется routing policy по назначению; TCP/UDP — транспорт.
5. Domain DIRECT и App Bypass — разные функции.
6. Default policy для unknown destination требует решения: Issue #1 конфликтует со старыми ADR/docs.
7. Запрещён global RELAY failure → DIRECT для must-relay.
8. Запрещён UDP/443 → DIRECT как постоянный workaround для неработающего relay UDP.
9. Relay пригоден не только по открытому порту; нужны handshake и user traffic evidence.
10. Смена активного relay требует controlled reconnect.
11. Payment webhook идемпотентен; статус перепроверяется у provider.
12. Referral bonus не должен начисляться за дублирующие платежи/устройства/повторное использование кода.
13. Telemetry/diagnostics не собирают browsing history, URL или payload трафика.
14. Все изменяющие admin-действия аудируются.
15. Backend/relay outage не должен блокировать запуск UI или оставлять устройство без интернета из-за частично поднятого TUN.

## 10. Концептуальная модель данных

| Сущность | Назначение | Основные атрибуты/связи |
|---|---|---|
| User | Учётная запись | id, normalized email, password hash, timestamps, ban state |
| Session / Refresh Token | Авторизованная сессия | user id, token hash, expiry/revocation in Redis |
| Device | Устройство | device id, user id, name/platform, timestamps/revocation |
| Subscription / Entitlement | Право доступа | user id, status, plan/period, active_until, source |
| Plan | Тариф | code, duration, amount, currency, availability |
| Order | Checkout order | user id, plan, amount, currency, status, provider reference |
| Payment | Платёж | order/user, provider id, amount, status, timestamps |
| Relay | VPN relay node | id, region, host, port, health/load/RTT, connection config |
| Rule Set | Версионированная маршрутизация | version, rules, created_at |
| User Exclusion | Domain overrides | user id, domain pattern |
| App Config | Client parameters | version, min client version, polling intervals, flags |
| Telemetry / Diag Event | Технические метрики | timestamp, relay, RTT, error, client/os; no browsing URL |
| Admin Audit Event | След admin actions | actor, action, target, details, timestamp |
| Referral Code / Relation | Реферальная механика | code, referrer, referred user, eligibility/bonus |

Это концептуальная модель, не указание менять текущую БД. Физические поля определяются migrations и repositories.

### 10.1 Статусы

**Connection:** DISCONNECTED → CONNECTING → TUN_STARTING → RELAY_CONNECTING → TRAFFIC_CHECKING → TRAFFIC_READY; ошибка ведёт в ERROR/CLEANUP; остановка — DISCONNECTING → DISCONNECTED.

**Relay health:** HEALTHY / DEGRADED / UNHEALTHY. Availability, handshake и traffic success измеряются раздельно.

**Order/payment:** CREATED/PENDING/CONFIRMED/FAILED/CANCELED/EXPIRED — точные enum values сверить с provider adapter и БД.

**Entitlement:** TRIAL/ACTIVE/EXPIRED/CANCELED/SUSPENDED — окончательный набор и семантику сверить с domain model. Отмена и истечение различаются.

## 11. API функциональные группы

Подтверждённые группы маршрутов из backend router:

| Группа | Маршруты | Доступ |
|---|---|---|
| Health | GET /health, /ready, /metrics | Public/ops согласно proxy policy |
| Auth | POST /register, /login, /logout, /refresh, /password/forgot, /password/reset | Public + rate limit |
| Profile | GET /me, PUT /me/password, DELETE /me | User JWT |
| Devices | GET /me/devices, DELETE /me/devices/{id} | User JWT |
| Client config | GET /rules, GET /config, GET /regions | Public |
| Relay | GET /servers | User JWT |
| Telemetry/Diagnostics | POST /telemetry, POST /diag | User JWT |
| Exclusions | GET/PUT /exclusions | User JWT |
| Plans/Billing | GET /plans, GET /payments, POST /orders, POST /payments, GET /subscription, POST /subscription/cancel | User JWT |
| Reminders/referral | GET/PUT /subscription/reminders, POST /subscription/referral/rotate | User JWT |
| Provider callbacks | POST /payments/webhook, /payments/platega/webhook, /payments/telegram/webhook | Provider-specific validation |
| Telegram checkout | POST /payments/telegram/create | User JWT |
| Admin | POST /rules, POST /config, GET/POST/DELETE /servers*, GET /users, subscription/ban actions, GET /admin/audit, GET /admin/diag | Admin credential |

API requirements: common error envelope and stable codes; idempotency for order/payment/webhook; pagination for users/devices/payments/audit; contract tests API↔Flutter; finite timeout/retry; config/rules version compatibility; no relay secrets in public/unauthorized endpoints; request size/content-type validation; rate limit on auth/reset/webhooks.

## 12. Security, privacy and audit

- Argon2id for passwords; access/refresh tokens in secure client storage.
- Refresh rotation/revocation on backend.
- Normalized email uniqueness at DB level.
- TLS and certificate validation for relay.
- Secrets must not appear in git, logs, errors or UI.
- Admin keys remain in operator context and are rotated.
- Provider webhooks require provider validation and server-side status verification.
- Telemetry is minimized, consent-aware and has retention.
- Account deletion considers sessions, devices, legally required payment records, aggregates and backups.
- Backups are encrypted, retained under policy and periodically restored in test.

Open repository/history requires recurring secret scanning. Removing a secret from the current file does not invalidate previously exposed credentials; rotate them.

## 13. Нефункциональные требования и release gates

| Область | Требование |
|---|---|
| Startup | UI opens if backend unavailable; no endless spinner |
| Connect | ≤5 sec target from original TZ; measure on physical device with conditions |
| Recovery | ≤10 sec target after network loss; prove Android and Windows |
| Reliability | Connected cannot mask absence of traffic |
| Availability | 99.9% target requires measurement window and definition |
| Performance | Measure API latency, connect latency, relay traffic success, error rate separately |
| Adaptivity | Android phone and Windows desktop layouts; no overflow; OS permissions |
| Accessibility | Touch targets, contrast, text scaling, Windows keyboard navigation |
| Compatibility | Publish minimum OS versions and validate before install/update |
| Updates | Soft/hard update with safe version/URL/hash validation and recovery |
| Privacy | No URLs, browsing history or traffic content |
| Observability | Correlation ID, structured errors, secret redaction, metrics without PII |

## 14. Acceptance Criteria

### AC-01 Auth
- Valid registration creates exactly one account.
- Normalized duplicate email is rejected.
- Login issues token pair.
- Refresh rotation rejects reused/revoked token.
- Forgot/reset does not reveal account existence and rejects reused code.

### AC-02 Startup
- Backend outage still leads to usable Login/Home within finite timeout.
- No startup request causes endless loading.
- Startup failure does not start TUN or block ordinary internet.

### AC-03 Entitlement
- Expired/blocked account cannot start a new VPN session.
- Status and expiry come from backend.
- Trial duration and renewal match approved commercial policy.

### AC-04 Connect
- Connect requires entitlement and available relay.
- UI shows Connecting during process.
- Connected appears only after Traffic Ready.
- Failed connect cleans TUN/routes/sockets/session.
- Retry is possible after failure.

### AC-05 Routing
- DIRECT traffic exits through ISP.
- Relay-required destination exits through relay.
- DNS hostname/IP association is preserved.
- Unknown destination follows approved default policy.
- No unapproved UDP/443→DIRECT or global RELAY→DIRECT fallback.

### AC-06 Recovery
- Android idle/screen-off/Wi-Fi↔LTE scenarios preserve or recover traffic.
- Windows idle/sleep/wake/network switch scenarios preserve or recover traffic.
- Disconnect leaves no stale default route.
- Recovery is bounded by attempt count and time.

### AC-07 Billing
- Order creation is idempotent.
- Only confirmed provider event activates entitlement.
- Pending/failed/canceled payment does not activate access.
- Duplicate webhook does not extend subscription twice.
- App return refreshes status through backend.

### AC-08 Settings
- Domain exclusion validates and syncs.
- App bypass is platform-gated.
- Sync failure is visible and retryable.

### AC-09 Profile/devices
- User sees only own devices.
- Revoke device revokes its session.
- Delete account ends sessions and follows approved deletion policy.

### AC-10 Admin
- Unauthorized request cannot mutate admin data.
- Grant/revoke/ban/unban create audit record.
- Relay/rules/config changes validate before publish.
- Failed mutation never shows false success.

### AC-11 Privacy
- Telemetry/diagnostics contain no URLs or browsing history.
- Support report excludes credentials/tokens/provider secrets.
- Consent precedes optional diagnostics upload.

## 15. QA Checklist — P0/P1

### P0 — blocks release
- [ ] Issue #1: Android DIRECT data path (TCP, DNS, IPv4/IPv6 policy).
- [ ] Issue #1: RELAY TCP real request/response.
- [ ] Issue #1: RELAY UDP real request/response or formally approved limitation.
- [ ] Issue #1: Split mode on real local and relay-required resources.
- [ ] Issue #1: DNS HostForIP and hostname-to-IP mapping.
- [ ] Issue #1: no relay loop or prohibited fallback workaround.
- [ ] Issue #2: Android idle 5/15/30 min, screen off/on, Wi-Fi↔LTE.
- [ ] Issue #2: Windows idle, sleep/wake, network disconnect/reconnect.
- [ ] Issue #2: detect Traffic Stalled and prove recovery.
- [ ] Issue #2: no stale routes after Disconnect.
- [ ] Issue #4: backend offline, timeout, relay offline, no healthy relay.
- [ ] Issue #4: TUN does not start when safe connection cannot be established.
- [ ] Issue #5: login-to-Traffic-Ready end-to-end on target devices.
- [ ] Physical-device evidence attached to issue/PR.

### P1 — before commercial public launch
- [ ] Production checkout provider approved and real payment E2E tested.
- [ ] Trial expiry, pending, failed payment, duplicate webhook verified.
- [ ] Android release APK signed and installed on clean device.
- [ ] Windows installer/update/connect/disconnect tested on clean Windows 10/11.
- [ ] Off-site backup restore verified against current runbook.
- [ ] Monitoring alert delivered to real owner.
- [ ] Secret scanning and rotation of previously exposed secrets completed.
- [ ] Terms/Privacy published at stable public URLs.
- [ ] Support process and response SLA defined.

## 16. Open questions — Product Owner

1. Scope ближайшего релиза: Android-only или Android + Windows?
2. Production payment flow: Telegram Stars, Platega, ЮKassa или несколько? Какие страны/валюты/возвраты?
3. Trial действительно 72 часа? С какого события начинается и можно ли получить повторно?
4. Final routing policy для unknown destination: DIRECT или RELAY? Issue #1 конфликтует со старыми ADR/docs.
5. Какие домены/категории являются must-relay, а какие direct?
6. Ручной выбор региона — основная функция или advanced option?
7. Referral входит в коммерческий MVP или остаётся post-MVP?
8. Retention для telemetry, diagnostic uploads, payment records и support?
9. Отмена — отключение автопродления или немедленное прекращение доступа?
10. Лимит устройств для каждого тарифа?
11. Какие языки/валюты/страны поддерживаются на первом рынке?
12. Где опубликованы Terms, Privacy, refund policy и support contact?

## 17. Open questions — Architect / Engineering

1. Какой точный контракт Traffic Ready на Android и Windows?
2. Где источник истины для connection/recovery state machine?
3. Какие текущие branches/PR содержат незавершённые P0 fixes?
4. Как синхронизируется routing policy между backend rules, Android Go core и Windows Go core?
5. Как relay credentials передаются клиенту и ротируются/отзываются?
6. Какие health checks проверяют реальный traffic, а какие только TCP/handshake?
7. Какова фактическая IPv6 policy каждой платформы?
8. Retention для Redis sessions, logs, diagnostics, telemetry aggregates и backups?
9. Как устроены idempotency keys для order/payment/webhook?
10. Каковы фактические production versions и migration level VPS относительно main?

## 18. Приоритетный план

| Приоритет | Работа | Владелец |
|---|---|---|
| P0-1 | Согласовать routing policy и единый policy contract | Product Owner + Architect |
| P0-2 | Закрыть Issue #1: DIRECT/RELAY/Split data path | Network/Core Developer + QA |
| P0-3 | Закрыть Issue #2: idle/recovery/stale routes | Network/Core Developer + QA |
| P0-4 | Закрыть Issue #4: startup/server unavailable/no blackhole | Client + Backend + QA |
| P0-5 | Закрыть Release Gate Issue #5 на Android и Windows | Tech Lead + QA |
| P1-1 | Утвердить и выполнить production payment E2E | Product Owner + Backend + QA |
| P1-2 | Синхронизировать PRD/FS/CurrentState/Backlog с main | BA + Tech Lead |
| P1-3 | Подтвердить privacy/retention/legal/support | Product Owner + Security |
| P1-4 | Утвердить коммерческий scope, тарифы и регионы | Product Owner + Marketing |

## 19. Передача Специалисту №3 — Marketing / SEO / Commercial Audit

Передаваемый baseline:
- StreamPass — интеллектуальная маршрутизация DIRECT/RELAY, не просто «ещё один VPN».
- До закрытия P0 нельзя обещать гарантированную бесперебойность, корректный split-routing или публичную production readiness.
- Нельзя обещать iOS/macOS; Windows требует отдельного подтверждения release readiness.
- Не рекламировать регионы без активных production relay.
- Не указывать способы оплаты, не утверждённые и не прошедшие реальный payment E2E.
- Не обещать auto-renewal, refunds, SLA или защиту от всех блокировок без доказательств.
- Маркетинговые гипотезы: простота «одна кнопка», автоматический выбор маршрута, сохранение прямого доступа к локальным сервисам, отсутствие ручной настройки. Подтвердить пользовательскими тестами и метриками.

**Рекомендуемая формулировка до релизной приёмки:** «StreamPass — приложение для интеллектуальной маршрутизации интернет-трафика с автоматическим выбором прямого или relay-подключения». Не позиционировать как полностью готовый коммерческий сервис до закрытия P0 и payment E2E.

## 20. Источники аудита

- README.md
- docs/02_TZ.md
- docs/02.2_FunctionalSpecification.md
- docs/03_CurrentState.md
- docs/04_Backlog.md
- docs/07.4_RoutingPolicy.md
- docs/08_API.md
- docs/09_Database.md
- docs/18_KnownIssues.md
- docs/18_KnownLimitations.md
- docs/34_SaaS_ProductScenarios.md
- docs/35_FS_ImplementationChecklist.md
- reports/Audit/StreamPass-Audit-Remediation-2026-12-10.md
- reports/Product/Business-Product-UX-Audit-2026-12-06.md
- reports/Product/UX-UI-Design-Audit-2026-12-09.md
- backend/internal/infrastructure/http/router/router.go
- client/lib/screens/*
- GitHub Issues #1, #2, #4, #5

---

**Итог:** документ является функциональным baseline и реестром решений/пробелов. Он не заменяет техническое проектирование Architect, реализацию Developer или физическую приёмку QA. Изменения сетевого ядра выполняются после согласования P0 требований.
