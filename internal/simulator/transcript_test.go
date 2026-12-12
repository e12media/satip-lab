package simulator_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

type sanitizedRTSPStep struct {
	Method    string `json:"method"`
	Status    int    `json:"status"`
	Headers   []string `json:"headers,omitempty"`
}

func TestSanitizedRTSPTranscript(t *testing.T) {
	steps := []sanitizedRTSPStep{
		{Method: "OPTIONS", Status: 200, Headers: []string{"Public"}},
		{Method: "DESCRIBE", Status: 200, Headers: []string{"Content-Type"}},
		{Method: "SETUP", Status: 200, Headers: []string{"Session", "Transport"}},
		{Method: "PLAY", Status: 200, Headers: []string{"Session"}},
		{Method: "TEARDOWN", Status: 200, Headers: []string{"Session"}},
	}
	if path := os.Getenv("SATIP_LAB_TEST_RTSP_TRANSCRIPT"); path != "" {
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		decoder := json.NewDecoder(file)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&steps); err != nil {
			t.Fatal(err)
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			t.Fatal("expected a single sanitized transcript")
		}
	}
	if len(steps) == 0 {
		t.Fatal("empty transcript")
	}

	address := os.Getenv("SATIP_LAB_TEST_RTSP_URL")
	if address == "" {
		cfg, sim := startGeneratedStreamSimulator(t)
		t.Cleanup(func() { stopTestSimulator(sim) })
		address = fmt.Sprintf("rtsp://127.0.0.1:%d/?src=1&freq=11494&pol=h&msys=dvbs2&sr=22000&pids=0,17,5100,5101,5102", cfg.RTSPPort)
	}
	tune, err := url.Parse(address)
	if err != nil || tune.Scheme != "rtsp" || tune.Hostname() == "" || tune.User != nil {
		t.Fatal("expected an RTSP tune URL without credentials")
	}
	port := tune.Port()
	if port == "" {
		port = "554"
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(tune.Hostname(), port), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	// Use a local UDP sink so RTSP replies can be read independently of RTP.
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero})
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	rtpPort := udp.LocalAddr().(*net.UDPAddr).Port
	if rtpPort == 65535 {
		t.Fatal("no adjacent RTCP port")
	}

	reader := bufio.NewReader(conn)
	headers := textproto.NewReader(reader)
	session := ""
	control := tune.String()
	for i, step := range steps {
		cseq := strconv.Itoa(i + 1)
		uri := tune.String()
		var extra string
		switch step.Method {
		case "OPTIONS":
		case "DESCRIBE":
			extra = "Accept: application/sdp\r\n"
		case "SETUP":
			uri = control
			extra = fmt.Sprintf("Transport: RTP/AVP;unicast;client_port=%d-%d\r\n", rtpPort, rtpPort+1)
		case "PLAY", "PAUSE", "GET_PARAMETER", "TEARDOWN":
			extra = "Session: " + session + "\r\n"
		default:
			t.Fatalf("unsupported transcript method %q", step.Method)
		}
		if _, err := fmt.Fprintf(conn, "%s %s RTSP/1.0\r\nCSeq: %s\r\n%s\r\n", step.Method, uri, cseq, extra); err != nil {
			t.Fatal(err)
		}
		status, err := headers.ReadLine()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(status+" ", fmt.Sprintf("RTSP/1.0 %d ", step.Status)) {
			t.Fatalf("%s returned %q, want status %d", step.Method, status, step.Status)
		}
		fields, err := headers.ReadMIMEHeader()
		if err != nil {
			t.Fatal(err)
		}
		if fields.Get("CSeq") != cseq {
			t.Fatalf("%s returned CSeq %q, want %s", step.Method, fields.Get("CSeq"), cseq)
		}
		for _, name := range step.Headers {
			if fields.Get(name) == "" {
				t.Fatalf("%s missing header %s", step.Method, name)
			}
		}
		if value := fields.Get("Session"); step.Method == "SETUP" && value != "" {
			session, _, _ = strings.Cut(value, ";")
		}
		if length := fields.Get("Content-Length"); length != "" {
			n, err := strconv.Atoi(length)
			if err != nil || n < 0 || n > 64*1024 {
				t.Fatalf("invalid RTSP Content-Length %q", length)
			}
			body := make([]byte, n)
			if _, err := io.ReadFull(reader, body); err != nil {
				t.Fatal(err)
			}
			if step.Method == "DESCRIBE" {
				for line := range strings.SplitSeq(string(body), "\n") {
					value, ok := strings.CutPrefix(strings.TrimSpace(line), "a=control:")
					if !ok || value == "*" || value == "" {
						continue
					}
					resolved, err := tune.Parse(value)
					if err != nil || resolved.Scheme != "rtsp" || !strings.EqualFold(resolved.Host, tune.Host) || resolved.User != nil {
						t.Fatalf("unexpected SDP media control %q", value)
					}
					control = resolved.String()
					break
				}
			}
		}
	}
}
