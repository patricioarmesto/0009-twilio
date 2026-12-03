-- ClickHouse es solo para reportes. Guarda una fila por cada cambio de un
-- mensaje (nunca se actualiza), así que el estado "actual" se calcula al leer.
-- Particionamos por mes para poder tirar historia vieja de a un bloque.
CREATE TABLE IF NOT EXISTS twilio.messages_report
(
    date       Date,
    message_id String,
    `to`       String,
    status     LowCardinality(String),
    attempts   UInt8
)
ENGINE = MergeTree()
PARTITION BY toYYYYMM(date)
ORDER BY (date, status);
