# 0009-twilio — ¿Cómo funciona Twilio?

Curso de nivel inicial · 2 mar 2027 · repo `patricioarmesto/0009-twilio`.

## Qué se construye

Un mini Twilio didáctico en localhost. No manda SMS reales: muestra cómo se
encadenan una API que encola, un worker que reintenta, un webhook firmado e
idempotente, un rate limit por destino y un reporte analítico. El código está
comentado en español rioplatense, explicando el porqué de cada decisión.

## Cómo correrlo

```bash
docker compose up
```

Abrir http://localhost:3000. No hace falta configurar nada: `.env` trae los
valores de prueba, incluido `TWILIO_WEBHOOK_SECRET=whsec_test`.

- Después de cambiar código: `docker compose up --build`.
- Si el puerto 3000 está ocupado: `FRONTEND_PORT=3009 docker compose up`.
- Para borrar todos los datos: `docker compose down -v`.

## Arquitectura en texto

```
Navegador ── :3000 ──> nginx (frontend React)
                          │
                          v
                    backend (Go, :8080)
  POST /messages ──> Redis (sliding window) ──> Postgres (queued)
                          │
                          v
                    Kafka: messages.events
                     │                    │
        grupo "sender"                    grupo "reporter"
        worker: proveedor simulado,       batch insert
        backoff, Postgres                      │
                                               v
  POST /webhooks/delivery ──> firma ──>   ClickHouse ──> GET /api/stats
  delivery_events + Postgres ──> Kafka
```

| Pieza | Código | Rol |
|---|---|---|
| API y webhook | `internal/api` | Valida, encola, verifica firmas, botones de simulación |
| Worker | `internal/worker` | Envía y reintenta |
| Reportes | `internal/report` | Consumer, batch insert y `/api/stats` |
| Estados | `internal/message` | `queued → sent → delivered / failed`, y `queued → failed` |
| Postgres | `internal/store` | Fuente de verdad del mensaje |
| Redis | `internal/ratelimit` | Cupo por destino y marca de "proveedor caído" |

El backend es un solo binario; API, worker y consumer de reportes corren como
goroutines y se comunican por Kafka y las bases.

### Endpoints

| Método y ruta | Respuestas |
|---|---|
| `POST /messages` `{to, body}` | 202, 400, 429 |
| `GET /messages` | Últimos 50 |
| `POST /webhooks/delivery` + `X-Signature` | 200, 400, 401, 404, 409 si el mensaje sigue en `queued` |
| `GET /api/stats?by-status`, `?by-day` | Agregados desde ClickHouse |
| `POST /simulate/provider-down` | El próximo envío falla la primera vez |
| `POST /simulate/delivery` `{message_id}` | El proveedor simulado firma y llama al webhook |
| `GET /health` | 200 |

## Alcance y decisiones de diseño

- El request no envía: guarda y encola ([ADR-001](docs/adr/ADR-001-envio-asincronico.md)).
- Hasta 3 intentos en total, con esperas de 1s y 2s. La serie sigue en 4s si se
  sube el máximo ([ADR-002](docs/adr/ADR-002-reintentos-con-backoff.md)).
- La firma HMAC (hexadecimal, sobre el body crudo) se verifica antes de tocar la
  base; `event_id UNIQUE` vuelve inocuos los repetidos
  ([ADR-003](docs/adr/ADR-003-webhook-firma-idempotencia.md)).
- `messages_report` guarda una fila por cambio. Las consultas de `/api/stats`
  reducen primero a una fila por mensaje y después agrupan por estado o por día,
  para contar mensajes y no eventos.
- Si falla la publicación del evento inicial, la API responde 202 igual y el
  mensaje queda en `queued`: un timeout no prueba que el evento se perdió. Si de
  verdad se perdió, queda en `queued`. Si falla una publicación posterior,
  Postgres queda correcto y solo se resiente el reporte.
- Solo el puerto 3000 se publica, y solo en `127.0.0.1`: los botones de
  simulación no tienen autenticación.

## Qué queda fuera a propósito

Telefonía real, compra de números, voz, WhatsApp, fraude con ML, Transactional
Outbox, DLT, Exactly-Once, Schema Registry, manejo fino de rebalancing y
monitoreo de producción. Están **fuera de alcance a propósito**: el objetivo es
entender el flujo de un mensaje ([ADR-004](docs/adr/ADR-004-fuera-de-alcance.md)).

## Cómo probar

1. Abrí http://localhost:3000 y apretá **Enviar SMS**. El mensaje pasa de
   `queued` a `sent`.
2. **Simular proveedor caído** y enviá otro: termina en `sent` con 2 intentos.
   Mirá el log con `docker compose logs -f backend`.
3. **Simular entrega** dos veces sobre el mismo mensaje: `processed` y después
   `already_processed`.
4. Enviá 6 SMS seguidos al mismo destino: el sexto devuelve 429.
5. Firma inválida:
   ```bash
   curl -i -X POST localhost:3000/webhooks/delivery -H 'X-Signature: mala' -d '{}'
   ```
6. De punta a punta, con el stack levantado: `bash scripts/smoke.sh`.
7. Tests: `go test ./...` y `cd frontend && npm ci && npm run build`.
