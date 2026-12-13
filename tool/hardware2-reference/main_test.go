package main

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/e12media/satip-lab/internal/channels"
)

func TestPrepareReferenceMapping(t *testing.T) {
	catalog := "../../fixtures/astra-19.2e-dach.yaml"
	channels, err := channels.LoadCatalogFile(catalog)
	if err != nil {
		t.Fatal(err)
	}
	media := t.TempDir()
	state := t.TempDir()
	packet := make([]byte, 188)
	packet[0] = 0x47
	for _, service := range channels {
		if err := os.WriteFile(filepath.Join(media, service.ID+".ts"), packet, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := prepare(catalog, media, state, "10.0.2.2"); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(state, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	rows, err := csv.NewReader(strings.NewReader(read("services.csv"))).ReadAll()
	if err != nil || len(rows) != 26 {
		t.Fatalf("mapping rows = %d, error = %v", len(rows), err)
	}
	satpi, mini, routes, relayRoutes := read("satpi.m3u"), read("minisatip.m3u"), read("mapping.m3u"), read("upstream.m3u")
	if !strings.Contains(read("SatPI.xml"), "<stream1>") || !strings.Contains(read("SatPI-upstream.xml"), "<stream3>") {
		t.Fatal("FILE and Child PIPE tuners must use their own stream indices")
	}
	for i, service := range channels {
		row := rows[i+1]
		if row[0] != service.ID || row[1] != strconv.Itoa(1000+service.Number) ||
			row[2] != strconv.Itoa(service.Frequency) || row[3] != strconv.Itoa(12001+i) {
			t.Fatalf("row %d does not preserve the mapping: %v", i, row)
		}
		if !strings.HasPrefix(row[5], "rtsp://10.0.2.2:31354/") ||
			!strings.HasPrefix(row[6], "rtsp://10.0.2.2:31454/") ||
			!strings.Contains(satpi, row[5]+"\n") || !strings.Contains(mini, row[6]+"\n") ||
			!strings.Contains(routes, `msys=file&uri="`+service.ID+`.ts"`) ||
			!strings.Contains(relayRoutes, `msys=childpipe&exec="pv%20-q%20-B%201316%20-L%20131600%20--%20`+service.ID+`.ts"`) {
			t.Fatalf("row %d does not match the served playlists: %v", i, row)
		}
	}
}

func TestPrepareRequiresMedia(t *testing.T) {
	err := prepare("../../fixtures/astra-19.2e-dach.yaml", t.TempDir(), t.TempDir(), "127.0.0.1")
	if err == nil || !strings.Contains(err.Error(), "das-erste-hd.ts") {
		t.Fatalf("missing media was not identified: %v", err)
	}
}
