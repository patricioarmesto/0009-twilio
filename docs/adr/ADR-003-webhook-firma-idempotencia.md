# ADR-003: Webhook con firma e idempotencia

Estado: aceptado.

## Contexto

La entrega la confirma el proveedor. Su aviso llega por una URL pública, puede
repetirse y puede llegar fuera de orden.

## Decisión

`X-Signature` es el HMAC-SHA256 hexadecimal del body crudo con
`TWILIO_WEBHOOK_SECRET`; se compara en tiempo constante antes de cualquier otra
cosa. En una transacción se bloquea el mensaje, se inserta el `event_id`
(`UNIQUE`) y se aplica la transición si es válida.

- Repetido: 200 `already_processed`.
- Mensaje en estado final: 200 `ignored`.
- Mensaje todavía en `queued`: 409 sin registrar el aviso, para que se reintente.

## Consecuencias

El navegador no puede marcar nada como entregado: el botón de simulación le pide
al backend que actúe de proveedor y el secret nunca sale del servidor. La firma
no incluye timestamp; un aviso capturado y reenviado queda neutralizado por el
`event_id`.
