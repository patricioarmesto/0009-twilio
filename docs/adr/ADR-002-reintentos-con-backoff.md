# ADR-002: Reintentos con backoff

Estado: aceptado.

## Contexto

La mayoría de las fallas del proveedor son pasajeras. Reintentar de inmediato
castiga a un servicio que ya está mal; reintentar sin control duplica SMS.

## Decisión

Máximo 3 intentos en total, esperando 1s después del primero y 2s después del
segundo (la fórmula sigue en 4s). `attempts` se incrementa en Postgres antes de
cada envío. Solo se envía si el mensaje sigue en `queued`. Agotados los intentos,
queda `failed`. Si falla la escritura del resultado, se reintenta la escritura y
no el envío. El id del mensaje serviría de clave de idempotencia con un proveedor
real; el simulado no descarta repetidos.

## Consecuencias

Un evento repetido no reenvía un mensaje ya `sent`. Si el worker muere entre el
envío y el `UPDATE`, solo la idempotencia del proveedor evitaría el duplicado; como
el simulado no la tiene, en este ejercicio ese SMS puede salir dos veces. La
espera ocurre dentro del consumidor y frena la cola: aceptable para la demo.
