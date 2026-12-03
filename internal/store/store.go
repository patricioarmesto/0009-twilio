// Package store es el acceso a Postgres, la fuente de verdad del mensaje.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/patricioarmesto/0009-twilio/internal/message"
)

var (
	ErrNotFound     = errors.New("mensaje inexistente")
	ErrNoTransition = errors.New("transición no permitida desde el estado actual")
)

type Store struct{ DB *sql.DB }

const columns = `id, "to", body, status, attempts, created_at`

type scanner interface{ Scan(...any) error }

func scan(row scanner) (m message.Message, err error) {
	err = row.Scan(&m.ID, &m.To, &m.Body, &m.Status, &m.Attempts, &m.CreatedAt)
	return m, err
}

func (s *Store) Create(ctx context.Context, to, body string) (message.Message, error) {
	return scan(s.DB.QueryRowContext(ctx,
		`INSERT INTO messages ("to", body) VALUES ($1, $2) RETURNING `+columns, to, body))
}

func (s *Store) Get(ctx context.Context, id string) (message.Message, error) {
	m, err := scan(s.DB.QueryRowContext(ctx, `SELECT `+columns+` FROM messages WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

func (s *Store) List(ctx context.Context) ([]message.Message, error) {
	// shortcut: últimos 50 sin paginar, paginar cuando la tabla de la demo no alcance.
	rows, err := s.DB.QueryContext(ctx, `SELECT `+columns+` FROM messages ORDER BY created_at DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []message.Message{}
	for rows.Next() {
		m, err := scan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

// StartAttempt anota el intento ANTES de llamar al proveedor. Si el proceso se
// muere en el medio, el contador ya subió y no reintentamos para siempre.
func (s *Store) StartAttempt(ctx context.Context, id string) (message.Message, error) {
	m, err := scan(s.DB.QueryRowContext(ctx,
		`UPDATE messages SET attempts = attempts + 1 WHERE id = $1 AND status = 'queued' RETURNING `+columns, id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNoTransition
	}
	return m, err
}

// Transition cambia el estado solo si sigue siendo `from`. El WHERE hace de
// compare-and-swap: entre dos escritores concurrentes gana uno solo.
func (s *Store) Transition(ctx context.Context, id string, from, to message.Status) (message.Message, error) {
	if !message.CanTransition(from, to) {
		return message.Message{}, ErrNoTransition
	}
	m, err := scan(s.DB.QueryRowContext(ctx,
		`UPDATE messages SET status = $1 WHERE id = $2 AND status = $3 RETURNING `+columns, to, id, from))
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNoTransition
	}
	return m, err
}

type DeliveryResult string

const (
	Processed        DeliveryResult = "processed"
	AlreadyProcessed DeliveryResult = "already_processed"
	Ignored          DeliveryResult = "ignored"
)

// ApplyDeliveryEvent registra el aviso y cambia el mensaje en UNA transacción.
// Si fueran dos pasos sueltos y el proceso se cayera en el medio, quedaría el
// aviso marcado como procesado con el mensaje sin actualizar, y el reintento del
// proveedor ya no serviría para arreglarlo.
func (s *Store) ApplyDeliveryEvent(ctx context.Context, eventID, kind, messageID string, to message.Status) (DeliveryResult, message.Message, error) {
	var none message.Message
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", none, err
	}
	defer tx.Rollback()

	// FOR UPDATE serializa los avisos que compiten por el mismo mensaje.
	m, err := scan(tx.QueryRowContext(ctx, `SELECT `+columns+` FROM messages WHERE id = $1 FOR UPDATE`, messageID))
	if errors.Is(err, sql.ErrNoRows) {
		return "", none, ErrNotFound
	} else if err != nil {
		return "", none, err
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO delivery_events (event_id, message_id, type) VALUES ($1, $2, $3) ON CONFLICT (event_id) DO NOTHING`,
		eventID, messageID, kind)
	if err != nil {
		return "", none, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return "", none, err
	} else if n == 0 {
		return AlreadyProcessed, m, nil
	}

	result := Processed
	switch {
	case message.CanTransition(m.Status, to):
		if _, err := tx.ExecContext(ctx, `UPDATE messages SET status = $1 WHERE id = $2`, to, messageID); err != nil {
			return "", none, err
		}
		m.Status = to
	case m.Status == message.Queued:
		// Todavía no figura como enviado. Hacemos rollback (no se graba el
		// event_id) para que el proveedor pueda reintentar más tarde.
		return "", none, fmt.Errorf("%w: %s -> %s", ErrNoTransition, m.Status, to)
	default:
		// Ya está en un estado final: reintentar no va a cambiar nada.
		result = Ignored
	}
	if err := tx.Commit(); err != nil {
		return "", none, err
	}
	return result, m, nil
}
