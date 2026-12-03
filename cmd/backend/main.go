// El backend es un solo binario con tres roles: API HTTP, worker de envío y
// consumer de reportes. Se hablan únicamente por Kafka y las bases, así que
// separarlos en tres containers sería mover estas goroutines a tres main.
package main

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"os"
	"time"

	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"

	"github.com/patricioarmesto/0009-twilio/internal/api"
	"github.com/patricioarmesto/0009-twilio/internal/events"
	"github.com/patricioarmesto/0009-twilio/internal/ratelimit"
	"github.com/patricioarmesto/0009-twilio/internal/report"
	"github.com/patricioarmesto/0009-twilio/internal/store"
	"github.com/patricioarmesto/0009-twilio/internal/worker"
)

// Sin configuración no arrancamos: un secret vacío aceptaría firmas de cualquiera.
func env(key string) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatalf("falta la variable %s", key)
	}
	return v
}

func main() {
	ctx := context.Background()
	db, err := sql.Open("postgres", env("POSTGRES_DSN"))
	if err != nil {
		log.Fatal(err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: env("REDIS_ADDR")})
	broker := env("KAFKA_BROKER")
	pub := events.NewPublisher(broker)
	st := &store.Store{DB: db}
	ch := report.ClickHouse{URL: env("CLICKHOUSE_URL"), User: env("CLICKHOUSE_USER"), Password: env("CLICKHOUSE_PASSWORD")}

	w := &worker.Worker{Store: st, Send: worker.SimulatedProvider(rdb), Publish: pub.Publish, Sleep: time.Sleep}
	go events.Consume(ctx, events.NewReader(broker, "sender"), w.Handle)
	go report.Run(ctx, events.NewReader(broker, "reporter"), ch)

	a := &api.API{
		Store:   st,
		Allow:   ratelimit.New(rdb).Allow,
		Publish: pub.Publish,
		FailNext: func(ctx context.Context) error {
			return rdb.Set(ctx, worker.FailNextKey, 1, 10*time.Minute).Err()
		},
		Secret:  env("TWILIO_WEBHOOK_SECRET"),
		SelfURL: "http://127.0.0.1:8080",
	}
	mux := http.NewServeMux()
	a.Routes(mux)
	mux.HandleFunc("GET /api/stats", ch.Stats)

	log.Print("backend escuchando en :8080")
	srv := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
