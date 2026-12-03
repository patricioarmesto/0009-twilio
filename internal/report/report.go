// Package report arma los reportes sobre ClickHouse.
//
// ¿Por qué Postgres es la fuente de verdad y ClickHouse solo reportes? Postgres
// da transacciones, UNIQUE y updates de una fila: lo que hace falta para decidir
// si un SMS ya se envió. ClickHouse está hecho para agregar millones de filas
// rapidísimo, pero no para modificarlas ni para garantizar unicidad, y además le
// llegan los datos con atraso, vía Kafka. Ninguna decisión de negocio lo consulta:
// si se borra, se pierden gráficos, no mensajes.
package report

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"

	"github.com/patricioarmesto/0009-twilio/internal/message"
	"github.com/segmentio/kafka-go"
)

// ClickHouse habla HTTP, así que no hace falta ningún driver.
type ClickHouse struct{ URL, User, Password string }

var client = &http.Client{Timeout: 10 * time.Second}

func (c ClickHouse) do(ctx context.Context, query string, body io.Reader) ([]byte, error) {
	q := url.Values{"database": {"twilio"}, "query": {query}, "output_format_json_quote_64bit_integers": {"0"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"/?"+q.Encode(), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-ClickHouse-User", c.User)
	req.Header.Set("X-ClickHouse-Key", c.Password)
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	out, err := io.ReadAll(res.Body)
	if err == nil && res.StatusCode != http.StatusOK {
		err = fmt.Errorf("clickhouse %d: %s", res.StatusCode, out)
	}
	return out, err
}

type row struct {
	Date      string         `json:"date"`
	MessageID string         `json:"message_id"`
	To        string         `json:"to"`
	Status    message.Status `json:"status"`
	Attempts  int            `json:"attempts"`
}

func (c ClickHouse) Insert(ctx context.Context, batch []message.Event) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, e := range batch {
		// date es el día en que se creó el mensaje, no el del evento: así un
		// SMS entregado después de medianoche sigue contando en su día.
		if err := enc.Encode(row{e.CreatedAt.UTC().Format(time.DateOnly), e.MessageID, e.To, e.Status, e.Attempts}); err != nil {
			return err
		}
	}
	_, err := c.do(ctx, "INSERT INTO messages_report FORMAT JSONEachRow", &buf)
	return err
}

// Run junta eventos y los inserta de a muchos. ClickHouse crea una "parte" en
// disco por cada INSERT: de a una fila se ahoga. Cortamos a las 100 filas o al
// segundo, lo que pase primero, y confirmamos offsets recién después de insertar.
// Si se cae entre ambos pasos habrá filas repetidas; las consultas lo toleran.
func Run(ctx context.Context, r *kafka.Reader, c ClickHouse) {
	for ctx.Err() == nil {
		first, err := r.FetchMessage(ctx)
		if err != nil {
			log.Printf("report: kafka: %v", err)
			time.Sleep(time.Second)
			continue
		}
		msgs := []kafka.Message{first}
		window, cancel := context.WithTimeout(ctx, time.Second)
		for len(msgs) < 100 {
			m, err := r.FetchMessage(window)
			if err != nil {
				break
			}
			msgs = append(msgs, m)
		}
		cancel()

		var batch []message.Event
		for _, m := range msgs {
			var e message.Event
			if err := json.Unmarshal(m.Value, &e); err != nil {
				log.Printf("report: evento ilegible, lo salteo: %v", err)
				continue
			}
			batch = append(batch, e)
		}
		for len(batch) > 0 && ctx.Err() == nil {
			if err := c.Insert(ctx, batch); err != nil {
				log.Printf("report: insert, reintento: %v", err)
				time.Sleep(2 * time.Second)
				continue
			}
			log.Printf("report: %d filas a ClickHouse", len(batch))
			break
		}
		if err := r.CommitMessages(ctx, msgs...); err != nil {
			log.Printf("report: commit: %v", err)
		}
	}
}

// Como la tabla tiene una fila por cambio, primero reducimos a una por mensaje
// quedándonos con el estado más avanzado. Un count() directo contaría el mismo
// SMS en queued, en sent y en delivered.
const latest = `(
  SELECT message_id,
         argMax(status, transform(status, ['queued', 'sent', 'delivered', 'failed'], [1, 2, 3, 3], 0)) AS status,
         min(date) AS date
  FROM messages_report GROUP BY message_id
)`

const (
	byStatus = `SELECT status, count() AS count FROM ` + latest + ` GROUP BY status ORDER BY status FORMAT JSONEachRow`
	byDay    = `SELECT toDate(date) AS day, count() AS count FROM ` + latest + ` GROUP BY day ORDER BY day FORMAT JSONEachRow`
)

// Stats responde GET /api/stats?by-status y GET /api/stats?by-day.
func (c ClickHouse) Stats(w http.ResponseWriter, r *http.Request) {
	var query string
	switch q := r.URL.Query(); {
	case q.Has("by-status"):
		query = byStatus
	case q.Has("by-day"):
		query = byDay
	default:
		http.Error(w, "usá ?by-status o ?by-day", http.StatusBadRequest)
		return
	}
	out, err := c.do(r.Context(), query, nil)
	if err != nil {
		log.Printf("stats: %v", err)
		http.Error(w, "reportes no disponibles", http.StatusBadGateway)
		return
	}
	rows := []json.RawMessage{}
	for _, line := range bytes.Split(bytes.TrimSpace(out), []byte("\n")) {
		if len(line) > 0 {
			rows = append(rows, line)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(rows); err != nil {
		log.Printf("stats: %v", err)
	}
}
