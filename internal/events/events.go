// Package events publica y consume el topic messages.events.
package events

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/patricioarmesto/0009-twilio/internal/message"
	"github.com/segmentio/kafka-go"
)

const Topic = "messages.events"

type Publisher struct{ Writer *kafka.Writer }

func NewPublisher(broker string) *Publisher {
	return &Publisher{Writer: &kafka.Writer{
		Addr:  kafka.TCP(broker),
		Topic: Topic,
		// La clave es el id del mensaje: todos sus eventos caen en la misma
		// partición y se leen en orden.
		Balancer:     &kafka.Hash{},
		RequiredAcks: kafka.RequireAll,
		BatchTimeout: 10 * time.Millisecond,
		WriteTimeout: 5 * time.Second,
	}}
}

func (p *Publisher) Publish(ctx context.Context, e message.Event) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return p.Writer.WriteMessages(ctx, kafka.Message{Key: []byte(e.MessageID), Value: b})
}

// NewReader crea un consumidor. Cada groupID recibe TODOS los eventos por su
// cuenta: el worker de envío y el de reportes leen el mismo topic sin pisarse.
func NewReader(broker, groupID string) *kafka.Reader {
	return kafka.NewReader(kafka.ReaderConfig{
		Brokers:     []string{broker},
		Topic:       Topic,
		GroupID:     groupID,
		StartOffset: kafka.FirstOffset,
		MaxWait:     500 * time.Millisecond,
	})
}

// Consume procesa de a un evento y confirma el offset recién cuando handle
// terminó bien. Es "al menos una vez": ante una caída el evento vuelve a llegar,
// y por eso quien lo procesa tiene que tolerar repetidos.
func Consume(ctx context.Context, r *kafka.Reader, handle func(context.Context, message.Event) error) {
	for ctx.Err() == nil {
		msg, err := r.FetchMessage(ctx)
		if err != nil {
			log.Printf("kafka: no pude leer: %v", err)
			time.Sleep(time.Second)
			continue
		}
		var e message.Event
		if err := json.Unmarshal(msg.Value, &e); err != nil {
			log.Printf("kafka: evento ilegible, lo salteo: %v", err)
		} else {
			// No avanzamos hasta que salga bien: confirmar un offset posterior
			// daría por procesado también este.
			for err := handle(ctx, e); err != nil && ctx.Err() == nil; err = handle(ctx, e) {
				log.Printf("kafka: reintento evento de %s: %v", e.MessageID, err)
				time.Sleep(time.Second)
			}
		}
		if err := r.CommitMessages(ctx, msg); err != nil {
			log.Printf("kafka: no pude confirmar offset: %v", err)
		}
	}
}
