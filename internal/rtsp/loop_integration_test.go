package rtsp

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/e12media/satip-lab/internal/config"
	"github.com/e12media/satip-lab/internal/lab"
	"github.com/e12media/satip-lab/internal/ts"
)

func TestFileLoopCadenceOverRTSP(t *testing.T) {
	const frames = 300
	const step = 3600
	// A 32 kHz AAC track fits exactly 375 access units in this 12-second loop.
	const audioStep = 90000 * 1024 / 32000
	const audioFrames = frames * step / audioStep
	const frameStart = 127920
	const audioStart = 126000
	const cycle = frames * step
	const videoPID, audioPID = 5101, 5102
	var fixture []byte
	// Match the handover's PCR range and short interval. Video cadence gives
	// 1,080,000 ticks while the previous PCR estimator gives 1,077,943.
	pcrStart := int64(63393)
	fixture = append(fixture, testLoopPCRPacket(videoPID, pcrStart)...)
	fixture = append(fixture, testLoopPCRPacket(videoPID, pcrStart+129)...)
	audioFrame := 0
	for frame := range frames {
		fixture = append(fixture, testLoopPESPacket(videoPID, 0xe0, frameStart+int64(frame)*step)...)
		for audioFrame < audioFrames && audioFrame*audioStep < (frame+1)*step {
			fixture = append(fixture, testLoopPESPacket(audioPID, 0xc0, audioStart+int64(audioFrame)*audioStep)...)
			audioFrame++
		}
		fixture = append(fixture, testLoopPCRPacket(videoPID, pcrStart+1000+int64(frame)*step)...)
	}
	lastPCR := int64(1141207)
	fixture = append(fixture, testLoopPCRPacket(videoPID, lastPCR)...)
	path := filepath.Join(t.TempDir(), "das-erste-hd.ts")
	if err := os.WriteFile(path, fixture, 0600); err != nil {
		t.Fatal(err)
	}

	for _, mode := range []string{"udp", "tcp"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			manager := lab.NewManager(lab.DefaultCatalog(), 1)
			server := NewServer(config.Config{BindAddress: "127.0.0.1", PublicHost: "127.0.0.1"}, &ts.Source{MediaDir: filepath.Dir(path)}, manager)
			if err := server.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = server.Stop() })
			conn, err := net.DialTimeout("tcp", server.listener.Addr().String(), 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			deadline := time.Now().Add(15 * time.Second)
			_ = conn.SetDeadline(deadline)
			reader := bufio.NewReader(conn)
			transport := "RTP/AVP/TCP;unicast;interleaved=0-1"
			readPacket := func() []byte {
				t.Helper()
				for {
					var header [4]byte
					if _, err := io.ReadFull(reader, header[:]); err != nil {
						t.Fatal(err)
					}
					if header[0] != '$' || header[1] > 1 {
						t.Fatalf("invalid interleaved header: %x", header)
					}
					packet := make([]byte, binary.BigEndian.Uint16(header[2:]))
					if _, err := io.ReadFull(reader, packet); err != nil {
						t.Fatal(err)
					}
					if header[1] == 0 {
						return packet
					}
				}
			}
			if mode == "udp" {
				udp, rtcp, rtpPort := listenUDPPortPair(t)
				defer udp.Close()
				defer rtcp.Close()
				_ = udp.SetDeadline(deadline)
				transport = fmt.Sprintf("RTP/AVP;unicast;client_port=%d-%d", rtpPort, rtpPort+1)
				var buf [2048]byte
				readPacket = func() []byte {
					t.Helper()
					n, _, err := udp.ReadFromUDP(buf[:])
					if err != nil {
						t.Fatal(err)
					}
					return buf[:n]
				}
			}
			write := func(method string, cseq int, uri, header string) {
				t.Helper()
				if _, err := fmt.Fprintf(conn, "%s %s RTSP/1.0\r\nCSeq: %d\r\n%s\r\n\r\n", method, uri, cseq, header); err != nil {
					t.Fatal(err)
				}
			}
			base := "rtsp://" + server.listener.Addr().String() + "/"
			write("SETUP", 1, base+"?src=1&freq=11494&pol=h&msys=dvbs2&sr=22000&pids=0,17,5100,5101,5102", "Transport: "+transport)
			setup := readRTSPResponse(t, reader)
			if !strings.HasPrefix(setup, "RTSP/1.0 200 OK") {
				t.Fatalf("SETUP failed: %s", setup)
			}
			_, session, ok := strings.Cut(setup, "\r\nSession: ")
			if !ok {
				t.Fatalf("missing Session header: %s", setup)
			}
			session, _, _ = strings.Cut(session, "\r\n")
			write("PLAY", 2, base, "Session: "+sessionIDFrom(session))
			if play := readRTSPResponse(t, reader); !strings.HasPrefix(play, "RTSP/1.0 200 OK") {
				t.Fatalf("PLAY failed: %s", play)
			}

			counts := make(map[uint16]int64)
			continuity := make(map[uint16]byte)
			var pcrCount int64
			var sequence uint16
			var lastRTPTimestamp uint32
			for counts[videoPID] < 3*frames+1 || counts[audioPID] < 3*audioFrames+1 {
				rtp := readPacket()
				if len(rtp) < 12+188 || (len(rtp)-12)%188 != 0 || rtp[0] != 0x80 || rtp[1]&0x7f != 33 {
					t.Fatalf("invalid MP2T RTP packet (%d bytes)", len(rtp))
				}
				if got := binary.BigEndian.Uint16(rtp[2:4]); got != sequence {
					t.Fatalf("RTP sequence = %d, want %d", got, sequence)
				}
				rtpTimestamp := binary.BigEndian.Uint32(rtp[4:8])
				if sequence > 0 && rtpTimestamp <= lastRTPTimestamp {
					t.Fatalf("RTP timestamp did not advance: %d after %d", rtpTimestamp, lastRTPTimestamp)
				}
				lastRTPTimestamp = rtpTimestamp
				sequence++
				for payload := rtp[12:]; len(payload) > 0; payload = payload[188:] {
					packet := payload[:188]
					pid := ts.PID(packet)
					counter := packet[3] & 15
					if previous, ok := continuity[pid]; ok {
						want := previous
						if packet[3]&0x10 != 0 {
							want = (want + 1) & 15
						}
						if counter != want {
							t.Fatalf("PID %d continuity counter = %d, want %d", pid, counter, want)
						}
					}
					continuity[pid] = counter
					if packet[3]&0x10 == 0 {
						const clocksPerCycle = frames + 3
						if pcrCount%clocksPerCycle == 0 {
							want := pcrStart + pcrCount/clocksPerCycle*cycle
							if got := testPCRBase(packet[6:12]); got != want {
								t.Fatalf("PCR at cycle %d = %d, want %d", pcrCount/clocksPerCycle, got, want)
							}
						}
						pcrCount++
						continue
					}
					start, cadence := int64(frameStart), int64(step)
					if pid == audioPID {
						start, cadence = audioStart, audioStep
					}
					want := start + counts[pid]*cadence
					pts := testLoopReadPTS(packet[13:18])
					if pts != want {
						t.Fatalf("PID %d timestamp %d = %d, want %d", pid, counts[pid]+1, pts, want)
					}
					counts[pid]++
				}
			}
			if mode == "udp" {
				write("TEARDOWN", 3, base, "Session: "+sessionIDFrom(session))
				if teardown := readRTSPResponse(t, reader); !strings.HasPrefix(teardown, "RTSP/1.0 200 OK") {
					t.Fatalf("TEARDOWN failed: %s", teardown)
				}
			} else if err := conn.Close(); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(time.Second); ; time.Sleep(10 * time.Millisecond) {
				status := manager.Status()
				if len(status.Sessions) == 0 && status.Tuners[0].State == "idle" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("stream did not release its session and tuner: %+v", status)
				}
			}
		})
	}
}

func testLoopPCRPacket(pid uint16, pcr int64) []byte {
	packet := testPCRPacket(pcr)
	packet[1], packet[2] = byte(pid>>8), byte(pid)
	packet[4] = 183
	return packet
}

func testLoopPESPacket(pid uint16, streamID byte, pts int64) []byte {
	packet := make([]byte, 188)
	copy(packet, []byte{0x47, 0x40 | byte(pid>>8), byte(pid), 0x10, 0, 0, 1, streamID, 0, 0, 0x80, 0x80, 5})
	copy(packet[13:], []byte{0x21 | byte(pts>>29)&0x0e, byte(pts >> 22), byte(pts>>14)&0xfe | 1, byte(pts >> 7), byte(pts<<1) | 1})
	return packet
}

func testLoopReadPTS(p []byte) int64 {
	return int64(p[0]&0x0e)<<29 | int64(p[1])<<22 | int64(p[2]&0xfe)<<14 | int64(p[3])<<7 | int64(p[4]>>1)
}
