-- Postgres es la fuente de verdad: si querés saber en qué estado está un SMS,
-- la respuesta sale de acá y de ningún otro lado.
CREATE TABLE IF NOT EXISTS messages (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    "to"       text NOT NULL CHECK ("to" <> ''),
    body       text NOT NULL CHECK (body <> ''),
    status     text NOT NULL DEFAULT 'queued'
               CHECK (status IN ('queued', 'sent', 'delivered', 'failed')),
    attempts   int  NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- El UNIQUE sobre event_id es la idempotencia del webhook: aunque dos copias del
-- mismo aviso lleguen en el mismo milisegundo, la base deja entrar una sola.
CREATE TABLE IF NOT EXISTS delivery_events (
    id         bigserial PRIMARY KEY,
    event_id   text NOT NULL UNIQUE,
    message_id uuid NOT NULL REFERENCES messages (id),
    type       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
