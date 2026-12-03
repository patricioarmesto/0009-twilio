package worker

import (
	"context"
	"errors"

	"github.com/patricioarmesto/0009-twilio/internal/message"
	"github.com/redis/go-redis/v9"
)

// FailNextKey es la marca que deja el botón "Simular proveedor caído".
const FailNextKey = "sim:provider_down"

// SimulatedProvider hace de operadora telefónica: no manda nada. Si está la
// marca, falla el PRIMER intento del próximo mensaje. GETDEL la lee y la borra en
// un solo paso, así la caída se consume una única vez.
func SimulatedProvider(r *redis.Client) func(context.Context, message.Message) error {
	return func(ctx context.Context, m message.Message) error {
		if m.Attempts != 1 {
			return nil
		}
		err := r.GetDel(ctx, FailNextKey).Err()
		if errors.Is(err, redis.Nil) {
			return nil
		}
		if err != nil {
			return err
		}
		return errors.New("proveedor caído (simulado): 503")
	}
}
