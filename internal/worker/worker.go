// Package worker envía los SMS encolados, con reintentos.
//
// ¿Por qué reintentar sin idempotencia duplicaría SMS? Porque "falló" muchas veces
// significa "no me llegó la respuesta": el proveedor pudo haber mandado el SMS y
// la conexión cortarse después. Y Kafka entrega "al menos una vez", así que el
// mismo evento puede volver a llegar. Nos defendemos en dos lugares:
//  1. antes de enviar miramos Postgres: si ya no está en queued, no se envía;
//  2. si el proveedor ya aceptó y lo que falla es anotarlo, reintentamos solo la
//     escritura, sin volver a enviar.
//
// Si el proceso se muere justo entre "envió" y "lo anoté", solo salva una clave
// de idempotencia del lado del proveedor (el id del mensaje). El simulado no
// descarta repetidos: con uno real hay que mandarle esa clave.
package worker

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/patricioarmesto/0009-twilio/internal/message"
	"github.com/patricioarmesto/0009-twilio/internal/store"
)

const MaxAttempts = 3

// Backoff devuelve la espera después del intento n: 1s, 2s, 4s... Esperar cada
// vez más le da aire a un proveedor caído en vez de martillarlo.
// Con MaxAttempts = 3 se usan 1s y 2s; después del tercer fallo no hay a quién esperar.
func Backoff(attempt int) time.Duration { return time.Second << (attempt - 1) }

type Store interface {
	Get(ctx context.Context, id string) (message.Message, error)
	StartAttempt(ctx context.Context, id string) (message.Message, error)
	Transition(ctx context.Context, id string, from, to message.Status) (message.Message, error)
}

type Worker struct {
	Store   Store
	Send    func(context.Context, message.Message) error // el proveedor
	Publish func(context.Context, message.Event) error
	Sleep   func(time.Duration)
}

// Handle devuelve error solo si conviene reprocesar el evento (la base no responde).
//
// shortcut: la espera del backoff frena al resto de la cola. Alcanza para una
// demo; con volumen real, los reintentos van a una cola con demora.
func (w *Worker) Handle(ctx context.Context, e message.Event) error {
	if e.Type != message.EventQueued {
		return nil
	}
	m, err := w.Store.Get(ctx, e.MessageID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	if m.Status != message.Queued {
		log.Printf("worker: %s ya está en %s, no lo vuelvo a enviar", m.ID, m.Status)
		return nil
	}
	// Los intentos viven en Postgres: si el worker se reinicia, sigue la cuenta.
	for m.Attempts < MaxAttempts {
		if m, err = w.Store.StartAttempt(ctx, e.MessageID); err != nil {
			return ignoreNoTransition(err)
		}
		log.Printf("worker: %s intento %d/%d", m.ID, m.Attempts, MaxAttempts)
		err = w.Send(ctx, m)
		if err == nil {
			log.Printf("worker: %s intento %d OK", m.ID, m.Attempts)
			return w.finish(ctx, m.ID, message.Sent, message.EventSent)
		}
		log.Printf("worker: %s intento %d falló: %v", m.ID, m.Attempts, err)
		if m.Attempts < MaxAttempts {
			w.publish(ctx, message.EventAttemptFailed, m)
			log.Printf("worker: %s reintento en %s", m.ID, Backoff(m.Attempts))
			w.Sleep(Backoff(m.Attempts))
		}
	}
	log.Printf("worker: %s sin más intentos, queda failed", m.ID)
	return w.finish(ctx, m.ID, message.Failed, message.EventFailed)
}

func (w *Worker) finish(ctx context.Context, id string, to message.Status, kind string) error {
	m, err := w.Store.Transition(ctx, id, message.Queued, to)
	// Acá no se puede devolver el error: reprocesar el evento volvería a llamar
	// al proveedor por un SMS que quizás ya salió. Insistimos solo con la base.
	for err != nil && !errors.Is(err, store.ErrNoTransition) && ctx.Err() == nil {
		log.Printf("worker: %s no pude anotar %s, reintento: %v", id, to, err)
		w.Sleep(time.Second)
		m, err = w.Store.Transition(ctx, id, message.Queued, to)
	}
	if err != nil {
		return ignoreNoTransition(err)
	}
	w.publish(ctx, kind, m)
	return nil
}

// Si Kafka falla acá, el mensaje ya quedó bien en Postgres; lo único que se
// atrasa o pierde es el reporte. No vale la pena reenviar un SMS por eso.
func (w *Worker) publish(ctx context.Context, kind string, m message.Message) {
	if err := w.Publish(ctx, message.NewEvent(kind, m)); err != nil {
		log.Printf("worker: no pude publicar %s de %s: %v", kind, m.ID, err)
	}
}

func ignoreNoTransition(err error) error {
	if errors.Is(err, store.ErrNoTransition) {
		return nil
	}
	return err
}
