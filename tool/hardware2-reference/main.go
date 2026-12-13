// Command hardware2-reference prepares the inputs and playlists for the
// hardware-free SatPI and minisatip reference stack.
package main

import (
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/e12media/satip-lab/internal/channels"
)

const (
	satpiRTSP = 31354
	miniRTSP  = 31454
)

var safeID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
var safeHost = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)

func main() {
	catalog := flag.String("catalog", "fixtures/astra-19.2e-dach.yaml", "source service catalog")
	media := flag.String("media", "", "directory of generated <service-id>.ts files")
	state := flag.String("state", "", "output directory for configuration and playlists")
	host := flag.String("host", "10.0.2.2", "hostname or IPv4 address advertised to clients")
	flag.Parse()
	if err := prepare(*catalog, *media, *state, *host); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func prepare(catalog, media, state, host string) error {
	if state == "" || media == "" || !safeHost.MatchString(host) {
		return errors.New("provide -media and -state directories and a valid -host")
	}
	services, err := channels.LoadCatalogFile(catalog)
	if err != nil {
		return err
	}
	if len(services) != 25 {
		return fmt.Errorf("reference fixture expects 25 services, got %d", len(services))
	}
	var routes, relayRoutes, table strings.Builder
	routes.WriteString("#EXTM3U\n")
	relayRoutes.WriteString("#EXTM3U\n")
	cw := csv.NewWriter(&table)
	_ = cw.Write([]string{"service_id", "sid", "astra_frequency_mhz", "reference_frequency_mhz", "media", "satpi_url", "minisatip_url"})
	for i := range services {
		service := &services[i]
		if !safeID.MatchString(service.ID) {
			return fmt.Errorf("unsupported reference service ID %q", service.ID)
		}
		file := service.ID + ".ts"
		info, err := os.Stat(filepath.Join(media, file))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size()%188 != 0 {
			return fmt.Errorf("%s must be a nonempty 188-byte MPEG-TS file: %v", file, err)
		}
		originalFreq := service.Frequency
		// SatPI's mapping is keyed by frequency alone, whereas the source
		// catalog carries multiple programs on some frequencies.
		service.Frequency = 12001 + i
		service.Delivery = "dvbs2"
		// The upstream mapping parser splits slash-separated tokens and its
		// FILE input does not percent-decode, so use working-directory names.
		writeRoute(&routes, *service, fmt.Sprintf("msys=file&uri=\"%s\"", file))
		// The SAT>IP adapter initially sends pids=none, then requests the
		// actual PID set on PLAY. Pace this finite TS input at the generator's
		// 1,052,800 bit/s so it cannot run out before the second request.
		// Only validated filenames are substituted in this private map.
		writeRoute(&relayRoutes, *service, fmt.Sprintf("msys=childpipe&exec=\"pv%%20-q%%20-B%%201316%%20-L%%20131600%%20--%%20%s\"", file))
		_ = cw.Write([]string{
			service.ID, strconv.Itoa(1000 + service.Number), strconv.Itoa(originalFreq), strconv.Itoa(service.Frequency),
			file, referenceURI(host, satpiRTSP, *service), referenceURI(host, miniRTSP, *service),
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return err
	}
	if err := os.MkdirAll(state, 0755); err != nil {
		return err
	}
	for name, content := range map[string]string{
		"SatPI.xml":          fmt.Sprintf(satPIConfig, 1, 1),
		"SatPI-upstream.xml": fmt.Sprintf(satPIConfig, 3, 3),
		"mapping.m3u":        routes.String(),
		"upstream.m3u":       relayRoutes.String(),
		"services.csv":       table.String(),
		"satpi.m3u":          channels.BuildM3U(host, satpiRTSP, services),
		"minisatip.m3u":      channels.BuildM3U(host, miniRTSP, services),
	} {
		if err := os.WriteFile(filepath.Join(state, name), []byte(content), 0644); err != nil {
			return err
		}
	}
	return nil
}

func writeRoute(routes *strings.Builder, service channels.Channel, query string) {
	fmt.Fprintf(routes, "#EXTINF:-1 satip-freq=\"%d\" satip-src=\"%d\",%s\nrtsp://@#1/?%s\n",
		service.Frequency, service.Src, service.ID, query)
}

func referenceURI(host string, port int, service channels.Channel) string {
	return fmt.Sprintf("rtsp://%s:%d/?%s", host, port, service.TuningQuery())
}

const satPIConfig = `<?xml version="1.0" encoding="UTF-8"?>
<data>
  <streams>
    <stream%d>
      <transformation>
        <transformEnable><value>true</value></transformEnable>
        <transformM3U><value>mapping.m3u</value></transformM3U>
        <advertiseAsType><value>1</value></advertiseAsType>
      </transformation>
      <filter><filterPCR><value>true</value></filterPCR></filter>
    </stream%d>
  </streams>
</data>
`
