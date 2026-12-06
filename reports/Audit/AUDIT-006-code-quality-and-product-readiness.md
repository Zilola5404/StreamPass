# AUDIT-006 — Аудит качества кода и работоспособности StreamPass

**Дата:** 2026-12-06  
**Репозиторий:** https://github.com/Zilola5404/StreamPass  
**Ветка:** `main`  
**Проверенная версия дерева:** `f160db5cbaea6dcfd7c8d267704e8f0e9ba37dc8`  
**Область:** документация, Go Core (Decision/DNS/TUN/transport), Windows sidecar, Flutter Windows integration, QA reports.  
**Тип проверки:** статический аудит исходников и документов через GitHub. Исполнение приложения на физическом Windows/Android-устройстве и сетевые E2E-тесты в рамках этого аудита не запускались.

---

# 1. Итоговый вердикт

## ❌ StreamPass нельзя считать готовым к релизу

В репозитории есть реальная реализация TUN/Wintun, Go routing core, Hysteria2, DNS resolver, Decision Engine и Windows Flutter integration. Это не макет. Однако в текущем коде обнаружены конкретные дефекты, способные приводить к зависанию потоков, потере пакетов и некорректной маршрутизации.

**Критический вывод:** утверждения документации о завершённости отдельных этапов не равны доказанной работоспособности полного пользовательского data-plane. Наиболее существенные проблемы находятся в `client/go_core/internal/tunbridge/bridge.go`.

### Оценка

| Область | Оценка | Комментарий |
|---|---:|---|
| Архитектурная декомпозиция | 68/100 | Есть разделение DNS / Rules / Decision / Transport, но transport содержит продуктовые fallback-решения |
| Качество Go data-plane | 42/100 | Есть потенциальные блокировки, искусственное закрытие TCP и неодинаковая обработка TCP/UDP |
| DNS и маршрутизация | 48/100 | Split DNS и IP pinning реализованы, но IPv6/AAAA политика ограничивает совместимость |
| Windows integration | 55/100 | Sidecar и underlay реализованы; остаются риски lifecycle, route ownership и неполного E2E |
| Тестовая доказательность | 35/100 | Много unit/contract tests, но физический Windows E2E не подтверждён |
| **Общая готовность к MVP-релизу** | **45/100** | **Release blocked** |

Оценки являются экспертной оценкой по статическому аудиту, а не результатом измерения производительности.

---

# 2. Что действительно реализовано

## 2.1 Backend и инфраструктура

По структуре репозитория и проектной документации присутствуют:
- Go backend с модулями авторизации, конфигурации, правил, relay, telemetry, billing и admin;
- PostgreSQL и Redis;
- Docker Compose, Caddy, Prometheus/Grafana;
- health monitor и CI workflow;
- миграции и API v1.

Документация `docs/03_CurrentState.md` указывает, что live-проверка ЮKassa пропущена, а часть платформенных и физических E2E проверок остаётся незавершённой.

## 2.2 Client Core

Подтверждено наличие:
- общего Go Core;
- Decision Engine и атомарного обновления правил;
- встроенных DIRECT/RELAY rules;
- DNS cache, DoH/UDP resolver, HostForIP и DNS route pinning;
- TUN bridge на sing-tun;
- Hysteria2 TCP/UDP transport;
- UDP/TCP underlay fallback для подключения к relay;
- Windows sidecar и локального IPC;
- выбора физического underlay интерфейса и очистки stale route.

## 2.3 Windows

Есть:
- `client/go_core/desktop`;
- `client/lib/services/windows_core_client.dart`;
- `client/lib/services/windows_traffic_engine.dart`;
- Wintun native build script;
- PowerShell verification scripts;
- тесты Windows-specific функций.

Но наличие кода и автоматических тестов не доказывает полноценный проход пользовательского трафика на реальном ПК.

---

# 3. Найденные дефекты и риски

## P0-1. TCP поток закрывается через 4 секунды без передачи данных

**Файл:** `client/go_core/internal/tunbridge/bridge.go`  
**Функция:** `pipeTCP`

В коде создаётся таймер `4 * time.Second`. По его срабатыванию, если `bytes.Load() == 0`, выполняются `cancel()`, `remote.Close()`, ожидание завершения копирования и возврат `false`.

Это не только диагностическая запись: соединение реально закрывается.

### Почему это дефект

Установленное TCP-соединение может законно не передавать payload более четырёх секунд:
- TLS handshake и серверная пауза;
- медленный origin/CDN;
- приложение открыло соединение заранее;
- сервер ждёт данные клиента;
- временная потеря пакетов/задержка в мобильной сети.

Таймер не отличает неисправность от допустимого idle периода. В результате продукт может сам разрывать соединения, которые операционная система и TCP стек ещё считают действительными.

### Требуемое исправление

- Удалить закрытие пользовательского TCP соединения только по условию «4 секунды нет payload».
- Разделить метрики idle/no-first-byte и реальное решение о retry.
- Диагностическое событие не должно автоматически означать DROP/Close.
- Если нужен timeout, определить отдельные таймауты connect, TLS/first-byte policy и idle timeout, согласованные с протоколом и требованиями приложения.
- Retry допустим только до передачи данных либо в рамках явно определённой безопасной политики; нельзя незаметно повторно проигрывать уже частично переданный поток.

**Приоритет: P0.**

## P0-2. Product path делает DIRECT → RELAY retry, хотя Routing Policy запрещает транспорту менять маршрут

**Файл:** `client/go_core/internal/tunbridge/bridge.go`  
**Функции:** `NewConnectionEx`, `NewPacketConnectionEx`

Для TCP при `ModeDirect` сначала вызывается DIRECT, а если `pipeTCP` вернул false, выполняется RELAY retry при пустом `ForceMode()`.

Аналогичная схема присутствует для UDP: DIRECT неуспех вызывает RELAY повтор.

### Конфликт с утверждённой политикой

`docs/07.4_RoutingPolicy.md` закрепляет:
- Rule Engine выбирает intended mode;
- Decision Engine определяет fallback policy;
- Transport выполняет выбранный режим и возвращает ошибку;
- transport не должен самостоятельно менять Mode;
- fallback разрешён только при `allow_direct_fallback=true` / `ModeFallback`.

В текущем коде `ModeDirect` сам по себе приводит к попытке RELAY после ошибки, без проверки отдельного разрешения правила.

### Последствия

- российские сайты и сервисы могут неожиданно выходить через иностранный relay;
- геолокация и антифрод российских банков/госуслуг могут видеть иностранный IP;
- поведение TCP и UDP скрыто отличается от заявленной Routing Policy;
- диагностика ошибочно воспринимает первоначальный DIRECT failure как причину переключения, хотя продуктовая политика такого перехода не разрешала.

### Требуемое исправление

- Удалить автоматический DIRECT→RELAY retry из Transport.
- Передавать результат DIRECT наверх в Decision Engine.
- Если продукт решит разрешить такой fallback для определённых правил, это должно быть явное поле/режим правила, а не общий retry для всех DIRECT.
- Добавить тесты: DIRECT-only никогда не вызывает Relay TCP/UDP; FALLBACK вызывает Relay-first и только затем DIRECT; RELAY must-relay не вызывает DIRECT.

**Приоритет: P0.**

## P0-3. RELAY UDP может зависнуть при завершении одной из сторон

**Файл:** `client/go_core/internal/tunbridge/bridge.go`  
**Функция:** `relayUDP`

Функция запускает две горутины:
1. читает пакеты из TUN и отправляет их через `hyUDP.Send`;
2. читает ответы через `hyUDP.Receive` и возвращает их в TUN.

После запуска вызывается `wg.Wait()`. Закрытие `hyUDP` находится в `defer`, то есть будет выполнено только после выхода из `wg.Wait()`.

### Риск

Обе горутины проверяют `ctx.Done()` до блокирующего Read/Receive, но отмена контекста сама по себе не гарантирует разблокировку уже заблокированного вызова. Если одна горутина завершилась из-за ошибки, а вторая осталась в блокирующем чтении, `wg.Wait()` может ждать бесконечно. При этом ресурс, который мог бы разблокировать чтение, ещё не закрыт из-за defer после Wait.

Это способно проявляться как зависшие UDP/QUIC flows, незавершающиеся соединения и утечка горутин/ресурсов.

### Требуемое исправление

- Ввести единый жизненный цикл UDP flow.
- При завершении любой стороны инициировать отмену и закрытие обоих endpoint-ов до ожидания всех горутин.
- Убедиться, что закрытие TUN packet connection и Hysteria UDP connection безопасно и идемпотентно.
- Ограничить время завершения и проверить отсутствие утечек goroutine под race/stress tests.
- Добавить тесты: cancel во время Receive; ошибка Send; ошибка WritePacket; закрытие TUN; relay disconnect.

**Приоритет: P0.**

## P0-4. IPv6 пользовательский трафик явно отбрасывается

**Файл:** `client/go_core/internal/tunbridge/bridge.go`  
**Функции:** `NewConnectionEx`, `NewPacketConnectionEx`

Для IPv6 literal destination код пишет `drop ipv6` и возвращает управление без проксирования.

**Файл:** `client/go_core/internal/dnscache/doh.go`  
**Функция:** `HandleQuery`

AAAA запросы не разрешаются обычным способом: вызывается prefetch A и возвращается пустой AAAA ответ.

### Последствия

- приложения, предпочитающие IPv6, могут терять доступ;
- часть CDN и сетей может работать медленнее из-за принудительного IPv4 fallback;
- сервисы, где IPv4 недоступен или отличается маршрут, могут не открываться;
- пользователь получает не полноценный dual-stack, а IPv4-only поведение.

Документ `docs/03_CurrentState.md` описывает IPv6 bypass / VPN IPv4-only как выбранный MVP-вариант. Это ограничение документировано, но оно всё равно является функциональным ограничением продукта и должно быть явно отражено в acceptance criteria и проверено на целевых сетях.

### Требуемое исправление

Принять одно из двух решений:
1. Реализовать корректную IPv6 обработку и маршрут до origin; или
2. Зафиксировать IPv4-only как явное ограничение MVP, обеспечить безопасный OS bypass IPv6 и доказать, что не возникает blackhole/утечки/зависания.

Нельзя одновременно объявлять полную поддержку интернет-трафика и молча отбрасывать IPv6 внутри TUN.

**Приоритет: P0 для универсального продукта; P1 только если IPv4-only официально принят для MVP.**

## P1-1. DNS-over-TLS (TCP/UDP 853) блокируется

**Файл:** `client/go_core/internal/tunbridge/bridge.go`

Порт 853 принудительно закрывается как для TCP, так и для UDP. Комментарий указывает, что это сделано, чтобы заставить ОС использовать внутренний DNS.

Это может быть осознанной политикой DNS hijack, но в текущем виде приложение, использующее собственный DoT resolver, получает DROP вместо прозрачной обработки или контролируемой ошибки. Пользовательские приложения могут иметь собственный DNS transport.

### Требуемое исправление

- Не блокировать произвольный порт 853 без согласованного DNS enforcement contract.
- Определить поддержку DoT/DoQ, исключение из TUN или безопасную маршрутизацию.
- Если системный DNS принудительно перенаправляется, делать это на уровне OS Route/DNS policy, а не случайным закрытием пользовательского TCP/UDP потока.
- Добавить тесты приложений с Private DNS и собственным resolver.

**Приоритет: P1.**

## P1-2. DNS foreign lookup имеет последовательные таймауты и fallback

**Файл:** `client/go_core/internal/dnscache/doh.go`

Foreign DNS:
- сначала DoH Cloudflare с budget 1.5 секунды;
- при ошибке Yandex UDP;
- затем 1.1.1.1 UDP.

Сам DoH transport содержит более длинные dial/TLS/header/client timeouts, хотя конкретный вызов ограничивается внешним context timeout.

### Риски

- на заблокированной/нестабильной сети каждый новый домен может добавить задержку;
- Yandex как fallback для произвольных зарубежных доменов может возвращать другую географическую картину DNS;
- последовательная схема увеличивает latency на cold cache;
- DNS ошибки и routing errors могут смешиваться.

### Требуемое исправление

- измерить p50/p95/p99 DNS latency по RU/foreign, cache hit ratio и SERVFAIL;
- определить резолверную политику с учётом географии и доступности;
- рассмотреть параллельный race нескольких разрешённых resolver-ов с ограниченным budget и корректной отменой;
- не считать успешный DNS ответ доказательством успешного data-plane;
- обеспечить корректные A и AAAA semantics согласно принятой IPv6 policy.

**Приоритет: P1.**

## P1-3. MTU=1400 используется как default без доказательства для каждого пути

**Файл:** `client/go_core/internal/tunbridge/bridge.go`

Если MTU не передан, используется 1400. В документах описаны диагностические варианты 1280/1350/1400, но в текущем аудите нет физического результата матрицы для разных сетей.

При Hysteria/QUIC encapsulation неверный MTU может приводить к fragmentation, PMTUD blackhole и повторным передачам.

### Требуемое исправление

- не выбирать MTU только по наличию константы;
- проверить PMTUD и поведение ICMP Packet Too Big;
- измерить HTTPS download/upload, loss и retransmission при нескольких MTU;
- протестировать Wi-Fi, Ethernet, LTE/5G и relay UDP/TCP underlay.

**Приоритет: P1.**

## P1-4. Windows underlay selection и route cleanup остаются чувствительными к системному состоянию

**Файлы:**
- `client/go_core/internal/protect/protect_windows.go`
- `client/go_core/internal/protect/route_windows.go`

Положительная сторона: код исключает виртуальные интерфейсы по имени и пытается выбрать default route NIC до TUN. Есть кэш выбранного интерфейса и удаление stale default routes.

Риски:
- имя интерфейса — эвристика, а не идентификатор принадлежности;
- кэш underlay может устареть после смены Wi-Fi/Ethernet/потери сети;
- fallback при ошибке чтения route table возвращает фиксированный gateway `10.10.0.2`;
- удаление default route по gateway требует проверки, что маршрут действительно принадлежит StreamPass и текущей session;
- несколько одновременных/аварийных сессий могут осложнить владение route.

### Требуемое исправление

- хранить interface index/LUID и список созданных маршрутов по session ID;
- не использовать имя как единственный критерий физического интерфейса;
- при network change инвалидировать underlay и перепроверять маршрут;
- cleanup должен удалять только маршруты, созданные данной сессией;
- не удалять произвольный default route при неоднозначном состоянии.

**Приоритет: P1.**

## P1-5. Ложное представление о качестве соединения

В `pipeTCP` успешный dial отдельно логируется, но `traffic_ready` выставляется при первом байте от remote. Это правильнее, чем считать handshake полноценным успехом.

Однако общий `traffic_ready` latch срабатывает на первый успешный поток и не означает, что все маршруты, DNS, UDP/QUIC или последующие потоки работают. Его нельзя использовать как единственный критерий качества сессии.

### Требуемое исправление

Разделить состояния:
- core_started;
- relay_handshake_ready;
- tun_ready;
- dns_ready;
- direct_probe_ok;
- relay_probe_ok;
- user_plane_first_byte;
- sustained_transfer_ok.

UI может показывать Connected после определённого согласованного gate, но QA должен видеть каждый независимый результат.

**Приоритет: P1.**

---

# 4. Соответствие Routing Policy и ТЗ

## 4.1 Что соответствует

- Есть единый Go Decision Engine.
- Есть Domain/CIDR rules.
- Есть split DNS и HostForIP pinning.
- Есть отдельные DIRECT/RELAY/FALLBACK modes.
- Есть попытка не допускать QUIC→DIRECT как постоянную политику.
- Есть Relay underlay fallback UDP→TCP.

## 4.2 Что противоречит документам

| Требование `docs/07.4_RoutingPolicy.md` | Фактический код | Результат |
|---|---|---|
| Transport не меняет выбранный Mode | DIRECT TCP/UDP failure автоматически вызывает RELAY retry | **Нарушение** |
| Fallback только по явной policy | DIRECT retry не проверяет allow_direct_fallback | **Нарушение** |
| Transport возвращает ошибку наверх | В части сценариев transport сам выбирает второй путь | **Нарушение** |
| Диагностика не должна ломать product traffic | 4s no-data timer закрывает TCP flow | **Нарушение/риск** |
| DNS обеспечивает имя↔IP | AAAA глобально подавляется | Ограничение dual-stack |
| Пользовательский трафик не должен теряться | IPv6 и DoT flows закрываются | Ограничение/потеря трафика |

## 4.3 DefaultMode

В текущих документах Routing Policy и Go коде зафиксировано `DefaultMode=RELAY`. Встроенные DIRECT правила для RU TLD добавляются перед backend rules, RELAY safety rules — после backend rules.

Это соответствует документу `docs/07.4_RoutingPolicy.md`, но имеет важную зависимость: RU IP-only соединения должны корректно попадать в DirectHostNearIP / HostForIP pin. Если DNS query не попал в локальный resolver, cache устарел или приложение использует собственный DNS/DoT, неизвестный IP может уйти в DefaultMode RELAY.

Поэтому DefaultMode RELAY — не автономно безопасный механизм. Его корректность зависит от полноты DNS interception, pinning и исключений. Необходимо тестировать IP-only, cached DNS, DoT/DoH, IPv6 и приложения со встроенным resolver.

---

# 5. Качество кода: положительные стороны

1. Есть разделение по пакетам: `decision`, `dnscache`, `hyconfig`, `protect`, `tunbridge`.
2. Есть unit tests для правил, DNS cache, endpoint matching, fallback, protect/route и traffic path.
3. Есть атомарное обновление правил.
4. Есть structured diagnostic events и bytes/first-byte instrumentation.
5. Hysteria2 используется как готовая реализация, собственный транспорт не разрабатывается.
6. Windows underlay защищается от очевидного routing loop.
7. Есть отдельные скрипты проверки Windows TUN/E2E.

Эти решения правильны по направлению, но не закрывают найденные дефекты.

---

# 6. Недостатки тестового покрытия и ложные PASS

В репозитории есть unit и integration tests, однако данный аудит не запускал `go test`, `flutter test`, Windows build или сетевые тесты. Поэтому нельзя утверждать, что текущий commit проходит CI или что сайты открываются.

Текущая QA документация сама признаёт, что физический Windows E2E должен быть выполнен отдельно. Следовательно:
- Unit PASS не равен Browser E2E PASS;
- Hysteria handshake PASS не равен Relay data-plane PASS;
- TUN adapter created не равен Internet traffic PASS;
- `traffic_ready` после одного байта не равен стабильному throughput;
- `result=ok`/dial success не должен означать transfer success.

Обязательная отчётность должна разделять Build, Unit, Integration, Live TUN, DNS E2E, DIRECT E2E, RELAY E2E, UDP E2E, Browser E2E и reconnect.

---

# 7. Что исправлять — строго по порядку

## Этап 1 — Data Plane Integrity (P0)

1. Убрать TCP close по 4-секундному отсутствию payload.
2. Убрать DIRECT→RELAY retry из TCP/UDP transport.
3. Перенести все fallback decisions в Decision Engine с проверкой явной policy.
4. Исправить завершение relayUDP: отмена + закрытие обоих endpoints до Wait.
5. Добавить тесты на отсутствие goroutine leaks и зависаний.

**Gate:** TCP/UDP flows не закрываются только из-за короткого idle; DIRECT-only не запускает RELAY; FALLBACK работает только по заданному контракту.

## Этап 2 — DNS и IP-family integrity

1. Зафиксировать IPv6 policy как полноценную поддержку или осознанный IPv4-only режим.
2. Убрать молчаливый DROP IPv6, если продукт заявляет dual-stack.
3. Пересмотреть глобальную блокировку DoT/UDP 853.
4. Измерить DNS cold/warm latency и SERVFAIL.
5. Проверить HostForIP на A/AAAA, CNAME, CDN/anycast, IP-only и cached connections.

**Gate:** RU домены DIRECT, целевые foreign домены RELAY, unknown behavior соответствует документу, DNS не создаёт blackhole.

## Этап 3 — Windows route ownership и lifecycle

1. Перейти от эвристики gateway к session-owned routes/interface identifiers.
2. Перепроверять underlay при смене сети.
3. Проверить повторный Connect/Disconnect и принудительное завершение sidecar.
4. Проверить восстановление default route после crash.
5. Проверить UAC/Administrator flow на чистой Windows 10/11.

**Gate:** после Connect/Disconnect/crash нет оставшегося default route, orphan process или потерянного физического underlay.

## Этап 4 — Реальная производительность

Измерить отдельно DIRECT и RELAY:
- DNS p50/p95/p99;
- TCP connect time;
- TLS/first-byte time;
- download/upload throughput;
- retransmissions;
- packet loss;
- RTT/jitter;
- UDP loss;
- CPU/RAM;
- MTU matrix.

Сравнивать без StreamPass и с StreamPass на одном устройстве, одном ISP, одном сервере и одном тестовом файле. Relay должен считаться полезным только если измеримо улучшает стабильность/доступность, а не просто успешно подключается.

---

# 8. Обязательная тестовая матрица

| Сценарий | Ожидаемое поведение | Критерий PASS |
|---|---|---|
| RU TCP (ya.ru, 2ip.ru) | DIRECT | Response body и bytes TX/RX > 0, egress IP локальный |
| RU critical (Госуслуги/S7) | DIRECT или app bypass согласно policy | Нет иностранного egress при DIRECT |
| Foreign TCP (Google/GitHub/YouTube) | RELAY по правилам | Relay egress, first byte, bytes TX/RX > 0 |
| Foreign UDP/QUIC | RELAY по правилу | Двусторонние datagrams, нет искусственного DROP |
| Unknown domain | DefaultMode согласно 07.4 | Фактический route совпадает с policy |
| IP-only cached flow | DNS pin / корректный default | Нет случайной смены режима |
| DNS A | Resolver + cache + pin | Валидный ответ и последующий route |
| DNS AAAA | Согласно утверждённой IPv6 policy | Нет скрытого blackhole |
| DoT/DoH приложения | Поддержка/явно документированная политика | Приложение не зависает из-за необъяснимого DROP |
| Relay down | Поведение по правилу | Must-relay не уходит в DIRECT; FALLBACK только при разрешении |
| Slow origin (>4s idle) | Соединение сохраняется | Flow не закрывается только из-за no-data timer |
| UDP cancellation | Все goroutines завершаются | Нет зависания и утечки |
| Network change | Underlay пересоздаётся | Трафик восстанавливается |
| 10 Connect/Disconnect cycles | Идемпотентный lifecycle | Нет orphan process/routes/sockets |

Для каждого сценария фиксировать: timestamp, session ID, hostname (только в локальном QA log, не telemetry), destination IP, selected mode, rule/reason, relay endpoint, dial duration, first-byte duration, bytes TX/RX, close reason и итоговый HTTP status.

---

# 9. Требования к исправлениям разработчика

Разработчик обязан:
- не добавлять новые домены/CIDR в качестве обхода этих дефектов;
- не менять DefaultMode без ADR и обновления Routing Policy;
- не использовать порт/протокол как продуктовую замену Decision Engine;
- не считать dial success доказательством передачи данных;
- не скрывать failed/partial flows под общим Connected;
- добавить regression tests до изменения поведения;
- приложить diff и результаты запуска команд;
- приложить физические E2E evidence для Windows и Android отдельно.

---

# 10. Файлы, которые необходимо проверить/изменить

## Основные

- `client/go_core/internal/tunbridge/bridge.go` — TCP no-data close, DIRECT→RELAY retry, UDP goroutine lifecycle, IPv6/DoT drops.
- `client/go_core/internal/decision/rule.go` — контракт DefaultMode и режимов.
- `client/go_core/internal/decision/defaults.go` — порядок и покрытие built-in rules; не расширять без доказательств.
- `client/go_core/internal/dnscache/doh.go` — AAAA suppression, resolver fallback, cache/pinning.
- `client/go_core/internal/dnscache/russian.go` — RU classification.
- `client/go_core/internal/protect/protect_windows.go` — underlay selection/cache.
- `client/go_core/internal/protect/route_windows.go` — route ownership/cleanup.
- `client/go_core/internal/hyconfig/connect_fallback.go`, `fallback.go` — relay endpoint fallback, отдельный от пользовательского destination fallback.
- `client/lib/services/windows_traffic_engine.dart`, `windows_core_client.dart` — process/IPC lifecycle и UI state.

## Документы после принятия решений

- `docs/07.4_RoutingPolicy.md`
- `docs/03_CurrentState.md`
- `docs/05_Bugs.md`
- `docs/10_Progress.md`
- `docs/17_CHANGELOG.md`
- `docs/18_KnownLimitations.md`
- `ai/CurrentTask.md`, `ai/LastSession.md`

---

# 11. Ограничения настоящего аудита

- Проверена ветка `main` на момент SHA, указанного в заголовке.
- Изучены документы и ключевые исходники, связанные с DNS, routing, TUN, Hysteria, Windows underlay и QA.
- Не выполнялся запуск приложения, браузера, relay VPS или реальной сетевой трассировки.
- Не запускались `go test ./...`, `go vet ./...`, `flutter test`, `flutter analyze` и Windows build в среде пользователя.
- Поэтому дефекты, непосредственно видимые в коде, отмечены как code-confirmed; сетевые симптомы и фактическое влияние на конкретный ISP требуют физического E2E подтверждения.
- Секреты и реальные relay credentials в отчёт не включались.

---

# 12. Финальный вердикт

## ❌ Release blocked — сначала исправить P0

Главные препятствия:
1. TCP flow может быть принудительно закрыт через 4 секунды без данных.
2. DIRECT transport самовольно запускает RELAY retry вопреки Routing Policy.
3. UDP RELAY lifecycle имеет риск зависания при блокирующих чтениях.
4. IPv6/AAAA и DoT поведение ограничивает совместимость и должно быть согласовано с продуктовым обещанием.
5. Полноценный физический E2E на Windows/Android не подтверждён этим аудитом.

**Рекомендация Chief Architect:** остановить расширение доменных списков и косметические изменения UI. Сначала закрыть P0 Data Plane Integrity, затем DNS/IP-family, затем физический E2E. Только после этого измерять и оптимизировать скорость.

---
*Отчёт подготовлен по состоянию исходников репозитория на указанном commit SHA. Это независимый статический аудит, не сертификат прохождения runtime QA.*
