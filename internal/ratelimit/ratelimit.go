// Package ratelimit limita cuántos SMS acepta cada destino.
//
// ¿Por qué en Redis y no en Postgres? Porque el contador se consulta y se escribe
// en CADA request, incluso en los que vamos a rechazar. Es un dato efímero (a los
// 60 segundos no le importa a nadie) y de altísima escritura. En Postgres habría
// que contar filas, bloquear para evitar carreras y limpiar la basura: justo
// cuando alguien te inunda de requests, le estarías pegando a la base que guarda
// la verdad. Redis lo resuelve en memoria, atómico y con expiración incluida.
package ratelimit

import (
	"context"
	"crypto/rand"
	"time"

	"github.com/redis/go-redis/v9"
)

// Sliding window: guardamos la hora de cada envío aceptado en un sorted set y
// contamos los de los últimos 60s. Con una ventana fija ("por minuto de reloj")
// podrías mandar 5 a las 12:00:59 y otros 5 a las 12:01:00.
//
// Va en un script Lua porque Redis lo ejecuta entero sin intercalar otros
// comandos: si contáramos y agregáramos por separado, dos requests simultáneos
// verían "4" y pasarían los dos.
var script = redis.NewScript(`
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', ARGV[1] - ARGV[2])
if redis.call('ZCARD', KEYS[1]) >= tonumber(ARGV[3]) then return 0 end
redis.call('ZADD', KEYS[1], ARGV[1], ARGV[4])
redis.call('PEXPIRE', KEYS[1], ARGV[2])
return 1
`)

type Limiter struct {
	Redis  *redis.Client
	Limit  int
	Window time.Duration
	Now    func() time.Time
}

func New(r *redis.Client) *Limiter {
	return &Limiter{Redis: r, Limit: 5, Window: time.Minute, Now: time.Now}
}

// Allow devuelve false si el destino ya agotó su cupo. Los rechazados no se
// anotan: insistir no te extiende el castigo.
func (l *Limiter) Allow(ctx context.Context, to string) (bool, error) {
	n, err := script.Run(ctx, l.Redis, []string{"rate:" + to},
		l.Now().UnixMilli(), l.Window.Milliseconds(), l.Limit, rand.Text()).Int()
	return n == 1, err
}
