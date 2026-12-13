package compatibility

import (
	"strings"
	"testing"
)

func TestImportProbeTranscriptDropsPrivateFields(t *testing.T) {
	out, err := ImportProbeTranscript([]byte(`{"session_id":"SECRET","rtsp":[{"method":"SETUP","status_line":"RTSP/1.0 200 OK SECRET","headers":{"session":"SECRET","transport":"source=SECRET","Authorization":"SECRET","CSeq":"123"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, field := range []string{`"method": "SETUP"`, `"status": 200`, `"Session"`, `"Transport"`} {
		if !strings.Contains(got, field) {
			t.Errorf("missing %s: %s", field, got)
		}
	}
	if strings.Contains(got, "SECRET") || strings.Contains(got, "Authorization") || strings.Contains(got, "CSeq") {
		t.Fatalf("private fields copied: %s", got)
	}
	for _, invalid := range []string{
		`{}`,
		`{"rtsp":[{"method":"GET","status_line":"RTSP/1.0 200 OK"}]}`,
		`{"rtsp":[{"method":"PLAY","status_line":"RTSP/1.0 +20 OK"}]}`,
		`{"rtsp":[{"method":"PLAY","status_line":"RTSP/1.0 200 OK"}]} {}`,
	} {
		if _, err := ImportProbeTranscript([]byte(invalid)); err == nil {
			t.Errorf("accepted %s", invalid)
		}
	}
}
