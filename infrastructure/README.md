# Monitoring (BL-021)

## Components

| Service | Role | Access |
|---------|------|--------|
| backend `/metrics` | HTTP counters + uptime | Docker network only (Caddy returns 404 publicly) |
| prometheus | scrape backend + node-exporter | `127.0.0.1:9090` |
| alertmanager | active and resolved alerts | `127.0.0.1:9093` |
| node-exporter | CPU / RAM / disk | internal |
| grafana | dashboards | `127.0.0.1:3000` |

## Env

```env
GRAFANA_ADMIN_USER=admin
GRAFANA_ADMIN_PASSWORD=<strong-password>
```

Grafana requires `GRAFANA_ADMIN_PASSWORD` with at least 16 characters.

Backend `/health` indicates liveness. Internal `/ready` returns 503 when PostgreSQL or Redis is unavailable. The Docker healthcheck and Prometheus readiness gauge use the same check. Alertmanager receives availability alerts and shows them locally. To deliver them to an operator, configure a receiver in `infrastructure/alertmanager/alertmanager.yml` on the deployment host and keep receiver credentials outside Git.

## Внешняя проверка StreamPass

GitHub Actions выполняет внешние HTTPS-пробы `/health` и `/api/v1/regions` каждые 15 минут. Отдельная проба проверяет TLS, персональную авторизацию Hysteria и выходной IP через HTTPS-запрос. Репозиторный секрет `STREAMPASS_MONITOR_RELAY_AUTH` должен принадлежать отдельной учётной записи мониторинга.

Telegram-оповещения используют репозиторные секреты `STREAMPASS_ALERT_TELEGRAM_TOKEN` и `STREAMPASS_ALERT_TELEGRAM_CHAT_ID`. Для личного чата нужно сначала открыть бота и нажать Start. Оповещение отправляется после трёх неудачных попыток проверки.

Откройте workflow **StreamPass external monitor** и запустите его вручную с `simulate_outage`. Проверки направятся на недоступные локальные порты GitHub runner и завершатся ошибкой. В журнале шага **Send Telegram alert** проверьте подтверждение Telegram, затем сверьте сообщение «StreamPass — тестовое оповещение» в целевом чате.

Расписание GitHub Actions может задерживаться. Результаты проб показывают доступность из сети раннера в момент проверки.

## SSH tunnel example

```bash
ssh -L 3000:127.0.0.1:3000 -L 9090:127.0.0.1:9090 -L 9093:127.0.0.1:9093 root@<server>
```

Then open http://127.0.0.1:3000 (dashboard **StreamPass Overview**).
