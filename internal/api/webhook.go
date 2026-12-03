package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/patricioarmesto/0009-twilio/internal/message"
	"github.com/patricioarmesto/0009-twilio/internal/store"
)

// Sign calcula el HMAC-SHA256 del body en hexadecimal.
func Sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// verify compara con hmac.Equal, que tarda lo mismo acierte o no: un == común
// permitiría adivinar la firma midiendo tiempos.
func verify(secret string, body []byte, signature string) bool {
	return secret != "" && hmac.Equal([]byte(Sign(secret, body)), []byte(signature))
}

type deliveryEvent struct {
	EventID   string `json:"event_id"`
	Type      string `json:"type"`
	MessageID string `json:"message_id"`
}

// deliveryWebhook recibe el aviso de entrega del proveedor.
//
// ¿Por qué nunca se confía en el cliente para marcar un mensaje como entregado?
// Porque el único que sabe si el SMS llegó es la operadora. Si el navegador (o
// cualquiera que conozca la URL) pudiera decirlo, los reportes y la facturación
// serían ficción. La firma prueba que el aviso viene de alguien que tiene el
// secret, y que el body no cambió en el camino.
//
// ¿Por qué tiene que ser idempotente? Porque el proveedor reintenta cuando no ve
// nuestro 200, aunque ya lo hayamos procesado. El mismo aviso VA a llegar dos
// veces: la segunda contestamos 200 (para que deje de insistir) sin tocar nada.
func (a *API) deliveryWebhook(w http.ResponseWriter, r *http.Request) {
	// La firma se calcula sobre los bytes crudos: re-serializar el JSON podría
	// cambiar espacios u orden y romperla.
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		writeError(w, http.StatusBadRequest, "body ilegible")
		return
	}
	// Primero la firma, antes de parsear o tocar la base.
	if !verify(a.Secret, raw, r.Header.Get("X-Signature")) {
		writeError(w, http.StatusUnauthorized, "firma inválida")
		return
	}
	var e deliveryEvent
	if err := json.Unmarshal(raw, &e); err != nil || e.EventID == "" || !uuidRe.MatchString(e.MessageID) {
		writeError(w, http.StatusBadRequest, "se esperan event_id, type y message_id (uuid)")
		return
	}
	var to message.Status
	switch e.Type {
	case message.EventDelivered:
		to = message.Delivered
	case message.EventFailed:
		to = message.Failed
	default:
		writeError(w, http.StatusBadRequest, "type desconocido")
		return
	}

	result, m, err := a.Store.ApplyDeliveryEvent(r.Context(), e.EventID, e.Type, e.MessageID, to)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
		return
	case errors.Is(err, store.ErrNoTransition):
		writeError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		fail(w, "webhook", err)
		return
	}
	if result == store.Processed {
		// Si esto falla, el estado ya es correcto y solo se resiente el reporte.
		if err := a.Publish(context.WithoutCancel(r.Context()), message.NewEvent(e.Type, m)); err != nil {
			log.Printf("webhook: no pude publicar %s de %s: %v", e.Type, m.ID, err)
		}
	}
	log.Printf("webhook: %s %s de %s -> %s", e.EventID, e.Type, e.MessageID, result)
	writeJSON(w, http.StatusOK, map[string]string{"result": string(result), "status": string(m.Status)})
}

// simulateDelivery hace de proveedor: arma el aviso, lo firma y le pega al
// webhook por HTTP, igual que lo haría un tercero. El navegador solo pide "que el
// proveedor avise"; nunca ve el secret.
//
// El event_id sale del id del mensaje a propósito: apretar el botón dos veces
// reproduce un aviso duplicado.
func (a *API) simulateDelivery(w http.ResponseWriter, r *http.Request) {
	var in struct {
		MessageID string `json:"message_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || !uuidRe.MatchString(in.MessageID) {
		writeError(w, http.StatusBadRequest, "message_id (uuid) es obligatorio")
		return
	}
	body, err := json.Marshal(deliveryEvent{"evt_delivered_" + in.MessageID, message.EventDelivered, in.MessageID})
	if err != nil {
		fail(w, "armar aviso", err)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, a.SelfURL+"/webhooks/delivery", bytes.NewReader(body))
	if err != nil {
		fail(w, "armar aviso", err)
		return
	}
	req.Header.Set("X-Signature", Sign(a.Secret, body))
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		fail(w, "llamar webhook", err)
		return
	}
	defer res.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.StatusCode)
	if _, err := io.Copy(w, res.Body); err != nil {
		log.Printf("simulate: %v", err)
	}
}
