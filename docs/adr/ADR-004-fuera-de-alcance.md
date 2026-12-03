# ADR-004: Qué queda fuera

Estado: aceptado.

## Contexto

El ejercicio es de nivel inicial y tiene que poder leerse entero.

## Decisión

Quedan **fuera de alcance a propósito**: telefonía real, compra de números, voz,
WhatsApp, fraude con ML, Transactional Outbox, DLT, Exactly-Once, Schema
Registry, manejo fino de rebalancing y monitoreo de producción.

## Consecuencias

El sistema entrega "al menos una vez" y el reporte es eventual. Un Postgres, un
broker y una partición alcanzan para mostrar el flujo.
