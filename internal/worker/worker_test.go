package worker

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/patricioarmesto/0009-twilio/internal/message"
	"github.com/patricioarmesto/0009-twilio/internal/store"
)

type fake struct {
	m              message.Message
	fallasAlAnotar int
}

func (f *fake) Get(context.Context, string) (message.Message, error) { return f.m, nil }

func (f *fake) StartAttempt(context.Context, string) (message.Message, error) {
	f.m.Attempts++
	return f.m, nil
}

func (f *fake) Transition(_ context.Context, _ string, from, to message.Status) (message.Message, error) {
	if f.fallasAlAnotar > 0 {
		f.fallasAlAnotar--
		return message.Message{}, errors.New("base caída")
	}
	if f.m.Status != from || !message.CanTransition(from, to) {
		return f.m, store.ErrNoTransition
	}
	f.m.Status = to
	return f.m, nil
}

func TestReintentos(t *testing.T) {
	casos := []struct {
		nombre   string
		fallas   int
		status   message.Status
		intentos int
		esperas  []time.Duration
	}{
		{"sale a la primera", 0, message.Sent, 1, nil},
		{"falla una vez", 1, message.Sent, 2, []time.Duration{time.Second}},
		{"proveedor muerto", 99, message.Failed, 3, []time.Duration{time.Second, 2 * time.Second}},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			f := &fake{m: message.Message{ID: "1", Status: message.Queued}}
			var esperas []time.Duration
			envios := 0
			w := &Worker{
				Store: f,
				Send: func(context.Context, message.Message) error {
					envios++
					if envios <= c.fallas {
						return errors.New("caído")
					}
					return nil
				},
				Publish: func(context.Context, message.Event) error { return nil },
				Sleep:   func(d time.Duration) { esperas = append(esperas, d) },
			}
			e := message.Event{Type: message.EventQueued, MessageID: "1"}
			// Dos veces: el evento repetido no tiene que mandar otro SMS.
			for range 2 {
				if err := w.Handle(context.Background(), e); err != nil {
					t.Fatal(err)
				}
			}
			if f.m.Status != c.status || f.m.Attempts != c.intentos || envios != c.intentos || !slices.Equal(esperas, c.esperas) {
				t.Fatalf("status=%s intentos=%d envíos=%d esperas=%v", f.m.Status, f.m.Attempts, envios, esperas)
			}
		})
	}
}

func TestSiFallaAnotarNoReenvia(t *testing.T) {
	f := &fake{m: message.Message{ID: "1", Status: message.Queued}, fallasAlAnotar: 5}
	envios := 0
	w := &Worker{
		Store:   f,
		Send:    func(context.Context, message.Message) error { envios++; return nil },
		Publish: func(context.Context, message.Event) error { return nil },
		Sleep:   func(time.Duration) {},
	}
	if err := w.Handle(context.Background(), message.Event{Type: message.EventQueued, MessageID: "1"}); err != nil {
		t.Fatal(err)
	}
	if envios != 1 || f.m.Status != message.Sent {
		t.Fatalf("envíos=%d status=%s", envios, f.m.Status)
	}
}

func TestBackoff(t *testing.T) {
	if Backoff(1) != time.Second || Backoff(2) != 2*time.Second || Backoff(3) != 4*time.Second {
		t.Fatal("el backoff tiene que ser 1s, 2s, 4s")
	}
}
