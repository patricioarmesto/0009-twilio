// Package api expone el HTTP de mensajes, el webhook de entrega y los botones de
// simulación.
package api

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"strings"

	"github.com/patricioarmesto/0009-twilio/internal/message"
	"github.com/patricioarmesto/0009-twilio/internal/store"
)

type Store interface {
	Create(ctx context.Context, to, body string) (message.Message, error)
	Get(ctx context.Context, id string) (message.Message, error)
	List(ctx context.Context) ([]message.Message, error)
	ApplyDeliveryEvent(ctx context.Context, eventID, kind, messageID string, to message.Status) (store.DeliveryResult, message.Message, error)
}

type API struct {
	Store    Store
	Allow    func(ctx context.Context, to string) (bool, error)
	Publish  func(context.Context, message.Event) error
	FailNext func(context.Context) error
	Secret   string
	SelfURL  string // a dónde "llama" el proveedor simulado
}

func (a *API) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /messages", a.createMessage)
	mux.HandleFunc("GET /messages", a.listMessages)
	mux.HandleFunc("POST /webhooks/delivery", a.deliveryWebhook)
	mux.HandleFunc("POST /simulate/provider-down", a.simulateProviderDown)
	mux.HandleFunc("POST /simulate/delivery", a.simulateDelivery)
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-([0-9a-fA-F]{4}-){3}[0-9a-fA-F]{12}$`)

// createMessage NO manda el SMS. Hablar con una operadora puede tardar segundos
// o fallar; si lo hiciéramos acá, el cliente quedaría colgado, un timeout no le
// diría si el SMS salió o no, y su reintento podría duplicarlo. Entonces:
// guardamos la intención, la encolamos y contestamos enseguida con un id para
// consultar. El envío (y los reintentos) son problema del worker.
func (a *API) createMessage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		To   string `json:"to"`
		Body string `json:"body"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	// shortcut: no validamos formato E.164, así que "+54 9 11" y "+54911" tienen
	// cupos distintos. Normalizar el número antes de usar esto con destinos reales.
	to := strings.TrimSpace(in.To)
	if to == "" || strings.TrimSpace(in.Body) == "" {
		writeError(w, http.StatusBadRequest, "to y body son obligatorios")
		return
	}
	// Postgres no guarda el byte cero en un text.
	if strings.ContainsRune(to+in.Body, 0) {
		writeError(w, http.StatusBadRequest, "to y body no pueden tener bytes nulos")
		return
	}
	// El límite va antes del INSERT: un pedido rechazado no deja rastro en la base.
	ok, err := a.Allow(r.Context(), to)
	if err != nil {
		fail(w, "rate limit", err)
		return
	}
	if !ok {
		writeError(w, http.StatusTooManyRequests, "máximo 5 SMS por minuto a ese destino")
		return
	}
	m, err := a.Store.Create(r.Context(), to, in.Body)
	if err != nil {
		fail(w, "crear mensaje", err)
		return
	}
	// Un error al publicar no prueba que el evento se haya perdido: un timeout
	// puede llegar después de que Kafka lo guardó. Si lo marcáramos failed o
	// contestáramos error, el cliente reintentaría y podría duplicar el SMS. El
	// mensaje ya está guardado: queda en queued y lo dejamos en el log.
	// shortcut: un evento perdido de verdad deja el mensaje en queued, agregar un
	// Transactional Outbox cuando eso no sea tolerable.
	if err := a.Publish(context.WithoutCancel(r.Context()), message.NewEvent(message.EventQueued, m)); err != nil {
		log.Printf("api: no pude confirmar el encolado de %s: %v", m.ID, err)
	}
	// 202 Accepted: "lo recibí", no "ya llegó".
	writeJSON(w, http.StatusAccepted, m)
}

func (a *API) listMessages(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.List(r.Context())
	if err != nil {
		fail(w, "listar", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) simulateProviderDown(w http.ResponseWriter, r *http.Request) {
	if err := a.FailNext(r.Context()); err != nil {
		fail(w, "simular caída", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "el próximo envío falla la primera vez"})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("api: respuesta: %v", err)
	}
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// El detalle queda en el log; al cliente no le contamos cómo estamos hechos.
func fail(w http.ResponseWriter, what string, err error) {
	log.Printf("api: %s: %v", what, err)
	writeError(w, http.StatusInternalServerError, "error interno")
}
