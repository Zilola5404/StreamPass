# StreamPass Relay Servers

> Ниже приведена историческая схема от 2026-08-07. Для действующего сервера `streampass-nl-01` используйте `194.150.220.106:443/UDP`. Рабочий API доступен по адресу `https://194-150-220-106.nip.io/api/v1`. Примеры регистрации из старой схемы предназначены для архивной справки.

## Роли серверов

| IP | Роль | Сервисы |
|----|------|---------|
| `212.43.156.33` | **Backend / API + Native Relay** | Docker: postgres, redis, backend, caddy, healthmonitor; **Hysteria2 native** UDP :443 |
| `212.43.157.167` | **VPN Relay (Hiddify)** | Hiddify Manager + Hysteria2 (sing-box), HAProxy :443 |

> `212.43.159.198` из старого ТЗ — **не используется**.

## Секреты

Пароли Hysteria **не коммитить** и **не класть в публичный `/downloads/`**.  
Хранить в `/etc/hysteria/config.yaml` на VPS и в `relay_servers.connection_config` (Postgres).  
Ротация: обновить yaml → `systemctl restart hysteria*` → UPDATE `connection_config`.

Hiddify split-профили для ручной проверки — только локально в `private/` (gitignored), шаблон без секретов: `downloads/hiddify-split.template.json`.

## Relay в PostgreSQL (production)

| id | region | host | port | тип |
|----|--------|------|------|-----|
| `nl-native-1` | `nl` | `212.43.156.33` | 443 | Native Hysteria (StreamPass) |
| `nl-amsterdam-1` | `nl` | `212.43.157.167` | 32528 | Hiddify / sing-box |
| `de-frankfurt-1` | `de` | `212.43.156.33` | 8443 | Region listener (same VPS; exit IP = NL until real DE VPS) |
| `pl-warsaw-1` | `pl` | `212.43.156.33` | 24443 | Region listener (same VPS; exit IP = NL until real PL VPS) |
| `fi-helsinki-1` | `fi` | `212.43.156.33` | 34443 | Region listener (same VPS; exit IP = NL until real FI VPS) |

Канонические коды регионов (BL-026): `de` Frankfurt, `nl` Amsterdam, `pl` Warsaw, `fi` Helsinki.
Каталог: `GET /api/v1/regions`. Скрипты: `scripts/setup-region-relays.sh`, `scripts/register-region-relays.sh`.

> **География:** DE/PL/FI listeners сейчас на том же NL VPS (для picker/ranking). Настоящие exit-IP в DE/PL/FI появятся после отдельных VPS.

### nl-native-1 — native Hysteria на backend-сервере

Установлен скриптом `scripts/setup-relay-hysteria.sh` (UDP 443, TCP 443 занят Caddy).

Формат `connection_config` (пароли **не хранить в Git** — подставлять из env/секрет-хранилища):

```
hysteria2://<AUTH_PASSWORD>@212.43.156.33:443/?obfs=salamander&obfs-password=<OBFS_PASSWORD>
```

Для самоподписанного сертификата добавьте в URI `&pinSHA256=<отпечаток>`.
При публичном сертификате клиент проверяет цепочку доверия и имя сервера.
При использовании короткоживущего сертификата Let's Encrypt оставьте проверку по цепочке, чтобы продление не требовало менять URI.

### nl-amsterdam-1 — Hiddify relay

Hiddify поднимает Hysteria2 на UDP-портах **32527** / **32528** (не 443).

Параметры берутся из Hiddify Admin / `singbox/configs/05_inbounds_4100_hysteria.json` на сервере.

```
hysteria2://<user-uuid>@212.43.157.167.sslip.io:32528/?obfs=salamander&obfs-password=<obfs-secret>&sni=212.43.157.167.sslip.io
```

**Важно:** в PostgreSQL должна храниться ссылка `hysteria2://…`, а не URL подписки Hiddify (`https://…/uuid/`).

## Регистрация / обновление relay в БД

На backend-сервере (`212.43.156.33`):

```bash
docker exec -it streampass-postgres-1 psql -U streampass -d streampass
```

```sql
-- Native relay (156.33) — подставьте реальные пароли из env, не из Git
INSERT INTO relay_servers (id, region, host, port, healthy, connection_config, updated_at)
VALUES (
  'nl-native-1', 'nl', '212.43.156.33', 443, true,
  'hysteria2://<AUTH_PASSWORD>@212.43.156.33:443/?obfs=salamander&obfs-password=<OBFS_PASSWORD>',
  NOW()
)
ON CONFLICT (id) DO UPDATE SET connection_config = EXCLUDED.connection_config, region = EXCLUDED.region, updated_at = NOW();

-- Hiddify relay (157.167)
UPDATE relay_servers
SET host = '212.43.157.167',
    port = 32528,
    region = 'nl',
    connection_config = 'hysteria2://...',
    healthy = true,
    updated_at = NOW()
WHERE id = 'nl-amsterdam-1';
```

Или через Admin UI `/admin/` → Relays / Admin API `POST /api/v1/servers`.

## Установка native Hysteria

Скрипт: `scripts/setup-relay-hysteria.sh` — чистый StreamPass relay без Hiddify.
Храните рядом с установочным скриптом файлы `scripts/relay-egress.acl` и `scripts/hysteria-relay-common.sh`.
Он закрывает доступ из туннеля к локальным сервисам, частным сетям и TCP-порту 25.

```bash
# На Ubuntu/Debian (root). UDP 443 — Caddy держит только TCP 443.
AUTH_PASSWORD='<secret>' OBFS_PASSWORD='<secret>' LISTEN_PORT=443 bash setup-relay-hysteria.sh
```

Для общего пароля укажите `AUTH_PASSWORD`. Для персональной авторизации задайте `RELAY_AUTH_HTTP_URL` и закрытые реквизиты Traffic Stats. `OBFS_PASSWORD` и `LISTEN_PORT` можно задать при необходимости. При смене `HYSTERIA_VERSION` передайте опубликованный `HYSTERIA_SHA256` для архитектуры VPS.

При загрузке с Windows передавайте файлы скриптов с окончаниями строк LF.

```powershell
scp scripts/setup-relay-hysteria.sh scripts/hysteria-relay-common.sh scripts/relay-egress.acl root@194.150.220.106:/root/
```

## Локальная проверка клиента

```powershell
$env:STREAMPASS_RELAY_URI = "hysteria2://<AUTH_PASSWORD>@212.43.156.33:443/?obfs=salamander&obfs-password=<OBFS_PASSWORD>"
cd client/go_core
go test -v -timeout 1m -run TestIntegrationHysteria ./internal/hyconfig/
```

Ожидание: `hysteria handshake OK`, foreign IP ≈ IP relay.

## Персональная авторизация relay

На сервере с backend и Hysteria настройте закрытые адреса для двух обратных вызовов. Callback backend публикуется Docker только на `127.0.0.1:8090`. Для Traffic Stats API используйте адрес шлюза Docker, доступный контейнеру по имени `host.docker.internal`. Этот адрес остаётся внутренним для VPS.

```yaml
auth:
  type: http
  http:
    url: http://127.0.0.1:8090/auth

trafficStats:
  listen: <docker-host-gateway-ip>:9999
  secret: <RELAY_STATS_SECRET>
```

Задайте в серверном `.env` случайные `RELAY_ACCESS_KEY`, `RELAY_STATS_SECRET` и `RELAY_STATS_URL=http://host.docker.internal:9999`. Длина каждого секрета — минимум 32 байта. Секреты в репозиторий не добавляйте. Для региональных relay на отдельных VPS нужен отдельный приватный маршрут для callback и Traffic Stats API.

В режиме персональной авторизации храните в каталоге URI без общего пароля. Backend вставляет учётные данные пользователя после проверки подписки. При блокировке, истечении доступа или смене пароля старые реквизиты не принимаются при новом подключении. Backend проверяет действующие соединения каждые 30 секунд и передаёт Hysteria отдельный идентификатор каждого отзываемого соединения. Hysteria завершает его при следующей передаче данных.

Переключайте backend и Hysteria в одном окне обслуживания. Перед заменой сохраните оба конфига и проверьте маршруты между backend и закрытым Traffic Stats API. После переключения проверьте подключение с действующим доступом и отключение после блокировки тестовой учётной записи.

Health Monitor проверяет TLS и авторизацию Hysteria на каждом объявленном UDP-адресе. В персональном режиме задайте `HEALTH_RELAY_AUTH` для отдельной учётной записи мониторинга с действующим доступом. При настройке `HEALTH_STATS_RELAY_ID` и `HEALTH_MAX_RELAY_SESSIONS` загрузка рассчитывается по числу соединений из Traffic Stats API для указанного relay. Время в каталоге измеряется от Health Monitor и не отражает задержку от устройства пользователя.

## Резервный TCP-мост

Соберите мост на машине сборки из `scripts/tcpunderlay` с указанием GOOS и GOARCH целевого VPS. Для текущего VPS это `linux/amd64`. Передайте готовый бинарник и укажите его в `TCP_UNDERLAY_BINARY` при запуске `scripts/setup-tcp-underlay.sh`. Установка запускает мост с динамическим системным пользователем и ограничением соединений.

Мост пересылает UDP только в локальный Hysteria. Он применяет лимит по адресу TCP-клиента. Сам Hysteria видит адрес локального моста, поэтому IP в его журнале не идентифицирует клиента резервного TCP-пути.

## SSH

- Рабочий backend и Hysteria relay: `ssh root@194.150.220.106`

**Пароли и секреты не хранить в Git.** После утечки в истории git — ротировать пароли relay на сервере.
