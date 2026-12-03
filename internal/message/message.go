// Package message define el mensaje, sus estados y los eventos que viajan por Kafka.
package message

import "time"

type Status string

const (
	Queued    Status = "queued"
	Sent      Status = "sent"
	Delivered Status = "delivered"
	Failed    Status = "failed"
)

// La máquina de estados existe porque los avisos llegan tarde, repetidos y
// desordenados. Si cualquier estado pudiera pisar a cualquier otro, un aviso
// viejo de "failed" borraría un "delivered" que ya le mostraste al cliente.
// delivered y failed son finales: no tienen salidas.
var transitions = map[Status][]Status{
	Queued: {Sent, Failed}, // failed desde queued: se agotaron los reintentos
	Sent:   {Delivered, Failed},
}

func CanTransition(from, to Status) bool {
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

type Message struct {
	ID        string    `json:"id"`
	To        string    `json:"to"`
	Body      string    `json:"body"`
	Status    Status    `json:"status"`
	Attempts  int       `json:"attempts"`
	CreatedAt time.Time `json:"created_at"`
}

const (
	EventQueued        = "message.queued"
	EventAttemptFailed = "message.attempt_failed"
	EventSent          = "message.sent"
	EventDelivered     = "message.delivered"
	EventFailed        = "message.failed"
)

// Event no lleva el body: los reportes no lo necesitan, y cuanto menos viaje el
// texto de un SMS (puede ser un código de acceso), mejor.
type Event struct {
	Type      string    `json:"type"`
	MessageID string    `json:"message_id"`
	To        string    `json:"to"`
	Status    Status    `json:"status"`
	Attempts  int       `json:"attempts"`
	CreatedAt time.Time `json:"created_at"`
}

func NewEvent(kind string, m Message) Event {
	return Event{Type: kind, MessageID: m.ID, To: m.To, Status: m.Status, Attempts: m.Attempts, CreatedAt: m.CreatedAt}
}
