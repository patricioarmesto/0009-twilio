#!/usr/bin/env bash
# Prueba de punta a punta contra el stack levantado. Uso: bash scripts/smoke.sh
set -euo pipefail
BASE="${BASE:-http://localhost:3000}"
SECRET="${TWILIO_WEBHOOK_SECRET:-whsec_test}"
RUN=$(date +%s)

ok()   { echo "  ok  $1"; }
die()  { echo "FALLÓ: $1" >&2; exit 1; }
code() { curl -s -o /dev/null -w '%{http_code}' "$@"; }
send() { curl -s -X POST "$BASE/messages" -d "{\"to\":\"$1\",\"body\":\"smoke\"}"; }
field() { sed -E "s/.*\"$1\":\"?([^,\"}]*).*/\1/"; }
msg()  { curl -s "$BASE/messages" | tr '{' '\n' | grep "$1"; }
wait_status() {
  for _ in $(seq 30); do
    [[ $(msg "$1" | field status) == "$2" ]] && return 0
    sleep 1
  done
  die "$1 no llegó a $2: $(msg "$1")"
}
webhook() { # body firma
  curl -s -w ' %{http_code}' -X POST "$BASE/webhooks/delivery" -H "X-Signature: $2" -d "$1"
}
sign() { printf '%s' "$1" | openssl dgst -sha256 -hmac "$SECRET" | awk '{print $NF}'; }

[[ $(code "$BASE/health") == 200 ]] || die health; ok health
[[ $(code -X POST "$BASE/messages" -d '{"to":""}') == 400 ]] || die validación; ok "400 sin to/body"

id=$(send "+54$RUN" | field id)
wait_status "$id" sent; ok "queued -> sent"

curl -sf -X POST "$BASE/simulate/provider-down" >/dev/null
id2=$(send "+55$RUN" | field id)
wait_status "$id2" sent
[[ $(msg "$id2" | field attempts) == 2 ]] || die "esperaba 2 intentos"; ok "proveedor caído: reintentó"

body="{\"event_id\":\"evt_$RUN\",\"type\":\"message.delivered\",\"message_id\":\"$id\"}"
[[ $(webhook "$body" mala) == *401 ]] || die "firma inválida"; ok "401 con firma inválida"
[[ $(webhook "$body" "$(sign "$body")") == *processed*delivered*200 ]] || die webhook; ok "delivered"
[[ $(webhook "$body" "$(sign "$body")") == *already_processed*200 ]] || die duplicado; ok "duplicado ignorado"
late="{\"event_id\":\"evt_late_$RUN\",\"type\":\"message.failed\",\"message_id\":\"$id\"}"
[[ $(webhook "$late" "$(sign "$late")") == *ignored*delivered*200 ]] || die "estado final"; ok "delivered no retrocede"

[[ $(curl -s -X POST "$BASE/simulate/delivery" -d "{\"message_id\":\"$id2\"}") == *processed* ]] || die simulate; ok "simular entrega"

codes=""
for _ in 1 2 3 4 5 6; do codes+="$(code -X POST "$BASE/messages" -d "{\"to\":\"+56$RUN\",\"body\":\"x\"}") "; done
[[ $codes == "202 202 202 202 202 429 " ]] || die "rate limit: $codes"; ok "sexto SMS: 429"

for _ in $(seq 20); do
  s=$(curl -s "$BASE/api/stats?by-status"); d=$(curl -s "$BASE/api/stats?by-day")
  [[ $s == *delivered* && $d == *day* ]] && break
  sleep 1
done
[[ $s == *delivered* && $d == *day* ]] || die "reportes: $s $d"; ok "reportes en ClickHouse"
# La tabla de reportes tiene una fila por cambio: la suma tiene que dar la
# cantidad de mensajes, no de eventos. La API lista hasta 50, más no se compara.
total=$(curl -s "$BASE/messages" | grep -o '"id"' | wc -l | tr -d ' ')
if (( total < 50 )); then
  for _ in $(seq 20); do
    sum=$(curl -s "$BASE/api/stats?by-status" | grep -o '"count":[0-9]*' | awk -F: '{n+=$2} END {print n+0}')
    (( sum == total )) && break
    sleep 1
  done
  (( sum == total )) || die "reportes cuentan $sum, hay $total mensajes"
  ok "reportes: un conteo por mensaje"
else
  echo "  --  conteo de reportes sin verificar (50+ mensajes; probá con docker compose down -v)"
fi
echo "Todo en orden."
