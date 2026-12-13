package simulator_test

import (
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/e12media/satip-lab/internal/config"
	"github.com/e12media/satip-lab/internal/vendorprofile"
	"golang.org/x/net/ipv4"
)

func TestSSDPDiscoveryThroughPlaylist(t *testing.T) {
	for _, profile := range []string{vendorprofile.NameGeneric, "tvheadend"} {
		t.Run(profile, func(t *testing.T) {
			testSSDPDiscovery(t, profile, nil)
		})
	}
}

func TestSSDPDiscoveryMulticast(t *testing.T) {
	name := os.Getenv("SATIP_LAB_TEST_MULTICAST_INTERFACE")
	if name == "" {
		t.Skip("set SATIP_LAB_TEST_MULTICAST_INTERFACE to the default IPv4 multicast interface")
	}
	iface, err := net.InterfaceByName(name)
	if err != nil {
		t.Fatal(err)
	}
	testSSDPDiscovery(t, vendorprofile.NameGeneric, iface)
}

func testSSDPDiscovery(t *testing.T, profile string, iface *net.Interface) {
	t.Helper()
	cfg, sim := startTestSimulatorWithConfig(t, func(cfg *config.Config) {
		cfg.Profile = profile
		probe, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero})
		if err != nil {
			t.Fatal(err)
		}
		cfg.SSDPort = probe.LocalAddr().(*net.UDPAddr).Port
		_ = probe.Close()
		cfg.PublicRTSPPort = 15554
	})
	t.Cleanup(func() { stopTestSimulator(sim) })

	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	destination := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: cfg.SSDPort}
	if iface != nil {
		destination.IP = net.IPv4(239, 255, 255, 250)
		packet := ipv4.NewPacketConn(conn)
		if err := packet.SetMulticastInterface(iface); err != nil {
			t.Fatal(err)
		}
		if err := packet.SetMulticastLoopback(true); err != nil {
			t.Fatal(err)
		}
	}
	search := func(target string, timeout time.Duration) ([]byte, error) {
		t.Helper()
		if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
			t.Fatal(err)
		}
		request := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:" + strconv.Itoa(cfg.SSDPort) + "\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: " + target + "\r\n\r\n"
		if _, err := conn.WriteToUDP([]byte(request), destination); err != nil {
			t.Fatal(err)
		}
		response := make([]byte, 4096)
		for {
			n, from, err := conn.ReadFromUDP(response)
			if err != nil {
				return nil, err
			}
			// Ignore other servers on the multicast network.
			if from.Port != cfg.SSDPort {
				continue
			}
			return response[:n], nil
		}
	}
	raw, err := search(config.SatIPSearchTarget, 2*time.Second)
	if err != nil {
		t.Fatalf("SAT>IP M-SEARCH: %v", err)
	}
	reply, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reply.Body.Close()
	location := reply.Header.Get("Location")
	if reply.StatusCode != http.StatusOK || location != cfg.DeviceDescriptionURL() || reply.Header.Get("ST") != config.SatIPSearchTarget {
		t.Fatalf("unexpected discovery response: %s", raw)
	}
	if iface == nil {
		if _, err := search("urn:schemas-upnp-org:device:MediaRenderer:1", 150*time.Millisecond); !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("unrelated M-SEARCH should time out, got %v", err)
		}
	}

	client := &http.Client{Timeout: 2 * time.Second}
	get := func(address string) []byte {
		t.Helper()
		resp, err := client.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: %s", address, resp.Status)
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	var description struct {
		Device struct {
			Type     string `xml:"deviceType"`
			Playlist string `xml:"urn:ses-com:satip X_SATIPM3U"`
		} `xml:"device"`
	}
	if err := xml.Unmarshal(get(location), &description); err != nil {
		t.Fatal(err)
	}
	if description.Device.Type != config.SatIPSearchTarget || description.Device.Playlist == "" {
		t.Fatalf("invalid SAT>IP device description: %+v", description)
	}
	base, err := url.Parse(location)
	if err != nil {
		t.Fatal(err)
	}
	playlist, err := base.Parse(description.Device.Playlist)
	if err != nil {
		t.Fatal(err)
	}
	if playlist.String() != cfg.M3UURL() {
		t.Fatalf("playlist URL = %s, want %s", playlist, cfg.M3UURL())
	}
	body := string(get(playlist.String()))
	if !strings.HasPrefix(body, "#EXTM3U") || !strings.Contains(body, "ZDF HD") {
		t.Fatalf("unexpected playlist: %s", body)
	}
	services := 0
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "rtsp://") {
			continue
		}
		tune, err := url.Parse(line)
		if err != nil {
			t.Fatal(err)
		}
		if tune.Host != net.JoinHostPort(cfg.PublicHost, strconv.Itoa(cfg.PublicRTSPPort)) || tune.Query().Get("freq") == "" {
			t.Fatalf("invalid advertised tune URL: %s", tune)
		}
		services++
	}
	if services != 5 {
		t.Fatalf("found %d tune URLs, want 5", services)
	}
}
