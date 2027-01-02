# API

Усі адреси сервера. Список зібрано з коду: кожен рядок відповідає одному `mux.Handle`.

Відповіді у форматі JSON. Помилка має вигляд `{"code": "...", "message": "...", "fields": {...}}`. Гроші скрізь у копійках.

Кабінет і адмінка працюють із cookie сесії. Покупцеві вхід не потрібен: замовлення й квиток відкриваються за посиланням із підписом (`?key=`).


## Покупець

| Метод | Адреса | Кому дозволено |
| --- | --- | --- |
| GET | `/api/events` | усі |
| GET | `/api/o/{slug}/events` | усі |
| GET | `/api/o/{slug}/events/{event}` | усі |
| POST | `/api/o/{slug}/orders` | усі |
| POST | `/api/o/{slug}/quote` | усі |
| GET | `/api/orders/{id}` | усі |
| POST | `/api/orders/{id}/cancel` | усі |
| POST | `/api/orders/{id}/pay` | усі |
| GET | `/api/site` | усі |
| GET | `/api/tickets/{code}` | усі |
| GET | `/api/tickets/{code}/qr.png` | усі |

## Вхід і реєстрація

| Метод | Адреса | Кому дозволено |
| --- | --- | --- |
| POST | `/api/auth/login` | усі |
| POST | `/api/auth/logout` | усі |
| GET | `/api/auth/me` | хто увійшов |
| POST | `/api/auth/password` | хто увійшов |
| POST | `/api/auth/register` | усі |
| GET | `/api/invites/{token}` | усі |
| POST | `/api/invites/{token}` | усі |

## Кабінет організатора

| Метод | Адреса | Кому дозволено |
| --- | --- | --- |
| GET | `/api/admin/{org}` | команда |
| PATCH | `/api/admin/{org}` | власник |
| GET | `/api/admin/{org}/audit` | власник |
| POST | `/api/admin/{org}/checkin` | команда |
| POST | `/api/admin/{org}/checkin/undo` | власник, менеджер |
| GET | `/api/admin/{org}/dashboard` | власник, менеджер |
| GET | `/api/admin/{org}/domains` | власник |
| POST | `/api/admin/{org}/domains` | власник |
| DELETE | `/api/admin/{org}/domains/{id}` | власник |
| POST | `/api/admin/{org}/domains/{id}/verify` | власник |
| GET | `/api/admin/{org}/events` | команда |
| POST | `/api/admin/{org}/events` | власник, менеджер |
| GET | `/api/admin/{org}/events/{id}` | команда |
| PUT | `/api/admin/{org}/events/{id}` | власник, менеджер |
| DELETE | `/api/admin/{org}/events/{id}` | власник, менеджер |
| GET | `/api/admin/{org}/events/{id}/door` | команда |
| POST | `/api/admin/{org}/events/{id}/status` | власник, менеджер |
| POST | `/api/admin/{org}/events/{id}/types` | власник, менеджер |
| PUT | `/api/admin/{org}/events/{id}/types/{type}` | власник, менеджер |
| DELETE | `/api/admin/{org}/events/{id}/types/{type}` | власник, менеджер |
| PUT | `/api/admin/{org}/events/{id}/hall` | власник, менеджер |
| GET | `/api/admin/{org}/finance` | власник |
| DELETE | `/api/admin/{org}/invites/{id}` | власник |
| GET | `/api/admin/{org}/orders` | власник, менеджер |
| GET | `/api/admin/{org}/orders.csv` | власник, менеджер |
| GET | `/api/admin/{org}/orders/{id}` | власник, менеджер |
| POST | `/api/admin/{org}/orders/{id}/refund` | власник, менеджер |
| POST | `/api/admin/{org}/orders/{id}/resend` | власник, менеджер |
| POST | `/api/admin/{org}/payouts` | власник |
| GET | `/api/admin/{org}/promos` | власник, менеджер |
| POST | `/api/admin/{org}/promos` | власник, менеджер |
| DELETE | `/api/admin/{org}/promos/{id}` | власник, менеджер |
| GET | `/api/admin/{org}/team` | власник |
| POST | `/api/admin/{org}/team` | власник |
| DELETE | `/api/admin/{org}/team/{user}` | власник |

## Адмінка платформи

| Метод | Адреса | Кому дозволено |
| --- | --- | --- |
| GET | `/api/platform/audit` | адміністратор, підтримка |
| GET | `/api/platform/emails` | адміністратор, підтримка |
| GET | `/api/platform/jobs` | адміністратор, підтримка |
| POST | `/api/platform/jobs/{id}/retry` | адміністратор |
| GET | `/api/platform/ledger` | адміністратор, підтримка |
| GET | `/api/platform/organizers` | адміністратор, підтримка |
| PATCH | `/api/platform/organizers/{id}` | адміністратор |
| GET | `/api/platform/overview` | адміністратор, підтримка |
| GET | `/api/platform/payouts` | адміністратор, підтримка |
| POST | `/api/platform/payouts/{id}/{decision}` | адміністратор |
| GET | `/api/platform/webhooks` | адміністратор, підтримка |

## Службові

| Метод | Адреса | Кому дозволено |
| --- | --- | --- |
| GET | `/api/tls/ask` | усі |
| POST | `/api/webhooks/{provider}` | усі |
| GET | `/healthz` | усі |

Чужий кабінет відповідає 404, а не 403: так не видно, чи існує організатор із таким номером.

`/api/tls/ask` і `/healthz` потрібні лише Caddy та перевіркам; ззовні Caddy їх не віддає.
