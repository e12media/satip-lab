package rtsp

import (
	"bytes"
	"net"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/e12media/satip-lab/internal/config"
	"github.com/e12media/satip-lab/internal/lab"
	"github.com/e12media/satip-lab/internal/ts"
)

func TestStrictTransportAndPIDs(t *testing.T) {
	conn := &fakeTCPConn{remote: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 4567}}
	const udp = "RTP/AVP;unicast;client_port=4000-4001"
	const tcp = "RTP/AVP/TCP;unicast;interleaved=0-1"
	const uri = "rtsp://127.0.0.1/?src=1&freq=11494&pol=h&msys=dvbs2&sr=22000&pids=0,5200"
	for _, tc := range []struct{ mode, offer string }{{"tcp", udp}, {"udp", tcp}, {"udp", udp + ";destination=239.1.1.1"}, {"udp", udp + ";destination=0.0.0.0"}, {"udp", udp + ";destination=malformed"}, {"tcp", tcp + "junk"}, {"tcp", "RTP/AVP/TCP;unicast;interleaved=bad"}, {"udp", udp + "9x"}, {"udp", udp + ";client_port=4544-4545"}, {"both", ""}, {"udp", "RTP/AVP;multicast;client_port=4000-4001"}, {"udp", "unknown;client_port=4100-4101"}, {"both", "RTP/AVP;unicast;client_port=1-66000"}} {
		server := NewServer(config.Config{ReceiverMode: "strict", Transport: tc.mode, TunerCount: 1}, &ts.Source{}, nil)
		reply := server.handleSetup(conn, request{uri: uri, headers: map[string]string{"transport": tc.offer}}, "7")
		if !strings.Contains(reply, "461 Unsupported Transport") || !strings.Contains(reply, "CSeq: 7") || len(server.lab.Status().Sessions) != 0 {
			t.Fatal(reply)
		}
	}
	server := NewServer(config.Config{ReceiverMode: "strict", Transport: "tcp", TunerCount: 1}, &ts.Source{}, nil)
	reply := server.handleSetup(conn, request{uri: uri, headers: map[string]string{"transport": tcp}}, "1")
	match := regexp.MustCompile("Session: ([0-9]+)").FindStringSubmatch(reply)
	if len(match) < 2 || server.lab.Status().Sessions[0].ServiceID != "arte-hd" {
		t.Fatal(reply)
	}
	id := match[1]
	defer server.stopAndDeleteSession(id)
	play := func(query string) {
		t.Helper()
		if got := server.handlePlay(request{uri: "rtsp://127.0.0.1/?" + query, headers: map[string]string{"session": id}}, "2"); !strings.Contains(got, "200 OK") {
			t.Fatal(got)
		}
	}
	play("")
	frame := waitForInterleavedFrame(t, conn, time.Second)
	for i := 16; i+188 <= len(frame); i += 188 {
		pid := ts.PID(frame[i : i+188])
		if pid != 0 && pid != 5200 && pid != 8191 {
			t.Fatal(pid)
		}
	}
	sess, _ := server.sessionByID(id)
	data := ts.SyntheticServiceTransport(ts.ServiceProfile{ID: "arte-hd", ServiceID: 1003, PMTPID: 5200, VideoPID: 5201, AudioPID: 5202})
	original := bytes.Clone(data)
	check := func(expected ...int) {
		t.Helper()
		filtered := sess.pids.Load().filter(data)
		if len(filtered) != len(data) || !bytes.Equal(original, data) {
			t.Fatal("loop modified")
		}
		seen := map[int]bool{}
		for i := 0; i < len(filtered); i += 188 {
			pid := int(ts.PID(filtered[i : i+188]))
			if pid != 8191 {
				seen[pid] = true
			}
		}
		for _, pid := range expected {
			if !seen[pid] {
				t.Fatalf("missing PID %d, got %v", pid, seen)
			}
			delete(seen, pid)
		}
		if len(seen) != 0 {
			t.Fatalf("unexpected PIDs %v", seen)
		}
	}
	check(0, 5200)
	play("addpids=17,18,5202")
	check(0, 5200, 17, 18, 5202)
	play("delpids=18,5202")
	check(0, 5200, 17)
	play("pids=5201")
	check(5201)
	play("pids=all")
	check(0, 16, 17, 18, 5200, 5201, 5202)
	play("delpids=all")
	check()
}

func TestPIDFilterIsolation(t *testing.T) {
	a, b := new(session), new(session)
	a.setPIDs(lab.Session{PIDs: []int{17}})
	b.setPIDs(lab.Session{PIDs: []int{18}})
	if a.pids.Load()[18] || b.pids.Load()[17] {
		t.Fatal("cross-session PID leak")
	}
}
