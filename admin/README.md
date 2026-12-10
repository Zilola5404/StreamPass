# StreamPass Admin Panel (BL-020)

Статический UI для операторов. Авторизация — заголовок `X-Admin-Key`.

## URL

```text
https://<host>/admin/
```

## Возможности

| Вкладка | API |
|---------|-----|
| Health | `GET /health`, `GET /servers/all` |
| Users | `GET /users` |
| Relays | `GET /servers/all`, `POST /servers`, `DELETE /servers/{id}` |
| Rules | `GET /rules`, `POST /rules` |
| Config | `GET /config`, `POST /config` |

Ключ только в `sessionStorage` вкладки.

Основной `ADMIN_API_KEY` должен содержать минимум 32 случайных байта. Для отдельных операторов задайте `ADMIN_OPERATOR_KEYS` списком `имя=ключ` через запятую. В журнале отображается имя учётной записи оператора или отпечаток основного ключа.

Панель, открытая через Caddy, обращается к API на том же домене. Для работы с другим сервером откройте его страницу `/admin/`.

## Deploy

`docker-compose` монтирует `./admin` в Caddy (`/srv/admin`). После pull на сервере:

```bash
docker compose up -d caddy
```
