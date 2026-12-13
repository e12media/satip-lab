package lab

import (
	"errors"
	"testing"
)

func TestReceiverSIDWinsOnSharedMux(t *testing.T) {
	const base = "src=1&freq=11494&pol=h&msys=dvbs2&sr=22000&fec=23&mtype=8psk&plts=on&ro=0.35"
	catalog := DefaultCatalog()
	for _, query := range []string{"&sid=1003", "&sid=1003&pids=all", "&pids=5202,17,5201,5200,0", "&pids=5200"} {
		service, _, err := catalog.matchService(base+query, true)
		if err != nil || service.ID != "arte-hd" {
			t.Fatalf("%s: service %s, error %v", query, service.ID, err)
		}
	}
	if _, _, err := catalog.matchService(base+"&sid=1002", true); !errors.Is(err, ErrServiceNotFound) {
		t.Fatalf("wrong mux SID: %v", err)
	}
	if _, _, err := catalog.matchService(base+"&sid=1003&sid=1001", true); !errors.Is(err, ErrInvalidTune) {
		t.Fatalf("ambiguous SID: %v", err)
	}
	service, _, err := catalog.MatchService(base + "&sid=1003&pids=all")
	if err != nil || service.ID != "das-erste-hd" {
		t.Fatalf("legacy match: service %s, error %v", service.ID, err)
	}
}
