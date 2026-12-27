# ADR-001: Envío asincrónico con cola

Estado: aceptado.

## Contexto

Entregar un SMS depende de un tercero lento y que a veces falla. Enviar dentro
del request deja al cliente esperando y, ante un timeout, sin saber si el SMS
salió.

## Decisión

`POST /messages` valida, aplica el rate limit, guarda en Postgres como `queued`,
publica en `messages.events` y responde 202. Un worker consume el topic y envía.

El rate limit vive en Redis (sorted set + script Lua, ventana deslizante de 60s):
es un dato efímero, de mucha escritura, que se consulta incluso para rechazar.

## Consecuencias

La API responde rápido aunque el proveedor esté caído. El cliente tiene que
consultar el estado después. Si el proceso muere entre el commit y la
publicación, o el evento se pierde, el mensaje queda en `queued`. Un error al
publicar no se informa como fallo: puede haber llegado igual. Evitar que un
mensaje quede así requiere un Transactional Outbox, fuera de alcance a propósito.
