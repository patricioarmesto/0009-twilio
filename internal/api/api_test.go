package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patricioarmesto/0009-twilio/internal/message"
)

func call(a *API, path, body, signature string) int {
	mux := http.NewServeMux()
	a.Routes(mux)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("X-Signature", signature)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Code
}

// Store queda en nil: si algún rechazo llegara a la base, el test explota.
func TestRechazosSinTocarLaBase(t *testing.T) {
	a := &API{Secret: "whsec_test", Allow: func(context.Context, string) (bool, error) { return false, nil },
		Publish: func(context.Context, message.Event) error { return nil }}
	body := `{"event_id":"e1","type":"message.delivered","message_id":"x"}`
	casos := []struct {
		nombre, path, body, firma string
		quiero                    int
	}{
		{"sin to", "/messages", `{"body":"hola"}`, "", 400},
		{"body en blanco", "/messages", `{"to":"+549","body":"  "}`, "", 400},
		{"byte nulo", "/messages", `{"to":"+549","body":"a\u0000b"}`, "", 400},
		{"rate limit", "/messages", `{"to":"+549","body":"hola"}`, "", 429},
		{"sin firma", "/webhooks/delivery", body, "", 401},
		{"firma de otro secret", "/webhooks/delivery", body, Sign("otro", []byte(body)), 401},
		{"body alterado", "/webhooks/delivery", body + " ", Sign("whsec_test", []byte(body)), 401},
		{"firma ok, id inválido", "/webhooks/delivery", body, Sign("whsec_test", []byte(body)), 400},
	}
	for _, c := range casos {
		if got := call(a, c.path, c.body, c.firma); got != c.quiero {
			t.Errorf("%s: %d, quería %d", c.nombre, got, c.quiero)
		}
	}
}

type soloCrea struct{ Store }

func (soloCrea) Create(context.Context, string, string) (message.Message, error) {
	return message.Message{ID: "1", Status: message.Queued}, nil
}

// El Store solo sabe crear: si ante el error la API intentara marcar failed, explota.
func TestErrorAlEncolarNoDaPorPerdidoElMensaje(t *testing.T) {
	a := &API{Store: soloCrea{}, Allow: func(context.Context, string) (bool, error) { return true, nil },
		Publish: func(context.Context, message.Event) error { return context.DeadlineExceeded }}
	if got := call(a, "/messages", `{"to":"+549","body":"hola"}`, ""); got != 202 {
		t.Fatalf("%d, quería 202", got)
	}
}
