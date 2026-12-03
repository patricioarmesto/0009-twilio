package message

import "testing"

func TestSoloTransicionesValidas(t *testing.T) {
	validas := map[[2]Status]bool{
		{Queued, Sent}: true, {Queued, Failed}: true,
		{Sent, Delivered}: true, {Sent, Failed}: true,
	}
	todos := []Status{Queued, Sent, Delivered, Failed}
	for _, from := range todos {
		for _, to := range todos {
			if got := CanTransition(from, to); got != validas[[2]Status{from, to}] {
				t.Errorf("%s -> %s = %v", from, to, got)
			}
		}
	}
}
