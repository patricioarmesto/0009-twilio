package ratelimit

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestVentanaDeslizante(t *testing.T) {
	mr := miniredis.RunT(t)
	l := New(redis.NewClient(&redis.Options{Addr: mr.Addr()}))
	now := time.Unix(1_000_000, 0)
	l.Now = func() time.Time { return now }
	allow := func(to string) bool {
		ok, err := l.Allow(context.Background(), to)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	// uno cada 10s: t=0..40
	for i := range 5 {
		if !allow("+549") {
			t.Fatalf("el envío %d tenía que pasar", i+1)
		}
		now = now.Add(10 * time.Second)
	}
	if allow("+549") {
		t.Fatal("el sexto en menos de un minuto tiene que rebotar")
	}
	if !allow("+541") {
		t.Fatal("el cupo es por destino")
	}
	now = now.Add(11 * time.Second) // t=61: solo venció el de t=0
	if !allow("+549") || allow("+549") {
		t.Fatal("tiene que liberarse exactamente un lugar")
	}
}
