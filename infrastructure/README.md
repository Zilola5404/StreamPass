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

GitHub Actions выполняет внешние HTTPS-пробы `/health` и `/api/v1/regions` каждые 15 минут. При наличии репозиторного секрета `STREAMPASS_MONITOR_RELAY_AUTH` отдельная проба проверяет TLS, персональную авторизацию Hysteria и выходной IP через HTTPS-запрос. Значение секрета должно принадлежать отдельной учётной записи мониторинга.

Откройте workflow **StreamPass external monitor** и запустите его вручную с `simulate_outage`. Проверки направятся на недоступные локальные порты GitHub runner и завершатся ошибкой. Рабочие адреса и рабочие реквизиты в этом режиме не используются. Если доставка настроена через GitHub, письма и уведомления зависят от настроек Actions у владельца. Проверка прихода сообщения получателю завершает учение.

Расписание GitHub Actions может задерживаться. Результаты проб показывают доступность из сети раннера в момент проверки.

## SSH tunnel example

```bash
ssh -L 3000:127.0.0.1:3000 -L 9090:127.0.0.1:9090 -L 9093:127.0.0.1:9093 root@<server>
```

Then open http://127.0.0.1:3000 (dashboard **StreamPass Overview**).
