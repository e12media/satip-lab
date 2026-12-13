package compatibility

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// ImportProbeTranscript extracts only the fields needed by the sanitized RTSP
// replay harness. Endpoint, session tokens, headers values and any unrecognized
// fields from the probe are excluded. This does not assign receiver provenance.
func ImportProbeTranscript(body []byte) ([]byte, error) {
	var probe struct {
		RTSP []struct {
			Method string            `json:"method"`
			Status string            `json:"status_line"`
			Header map[string]string `json:"headers"`
		} `json:"rtsp"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&probe); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("expected a single probe object")
	}
	if len(probe.RTSP) == 0 || len(probe.RTSP) > 100 {
		return nil, fmt.Errorf("expected 1 to 100 RTSP exchanges")
	}
	type step struct {
		Method  string   `json:"method"`
		Status  int      `json:"status"`
		Headers []string `json:"headers,omitempty"`
	}
	out := make([]step, 0, len(probe.RTSP))
	for i, exchange := range probe.RTSP {
		switch exchange.Method {
		case "OPTIONS", "DESCRIBE", "SETUP", "PLAY", "PAUSE", "GET_PARAMETER", "TEARDOWN":
		default:
			return nil, fmt.Errorf("exchange %d: unexpected RTSP method", i+1)
		}
		parts := strings.Fields(exchange.Status)
		if len(parts) < 2 || parts[0] != "RTSP/1.0" {
			return nil, fmt.Errorf("exchange %d: invalid RTSP status", i+1)
		}
		status, err := strconv.Atoi(parts[1])
		if err != nil || len(parts[1]) != 3 || status < 100 || status > 599 {
			return nil, fmt.Errorf("exchange %d: invalid RTSP status code", i+1)
		}
		record := step{Method: exchange.Method, Status: status}
		for _, name := range []string{"Public", "Content-Type", "Session", "Transport"} {
			for key, value := range exchange.Header {
				if strings.EqualFold(name, key) && strings.TrimSpace(value) != "" {
					record.Headers = append(record.Headers, name)
					break
				}
			}
		}
		out = append(out, record)
	}
	return json.MarshalIndent(out, "", "  ")
}
