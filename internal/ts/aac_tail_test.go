package ts

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestTrimLoopAudioTailKeepsSharedClockAndPacketPositions(t *testing.T) {
	const audioPID = 0x101
	const startPTS = 126000
	const cycle = 1080000
	const audioStep = 1920
	// A 12-second video loop has room for 562.5 ADTS frames at 48 kHz.
	// The last PES starts at frame 561 and contains three AAC frames.
	first := loopAudioPacket(audioPID, startPTS, 1)
	lastPTS := int64(startPTS + 561*audioStep)
	last := loopAudioPacket(audioPID, lastPTS, 3)
	payload := append(append([]byte(nil), first...), last...)
	want := append(append([]byte(nil), first...), loopAudioPacket(audioPID, lastPTS, 2)...)
	original := append([]byte(nil), payload...)

	if got := trimLoopAudioTail(payload, cycle); !bytes.Equal(got, want) {
		t.Fatal("expected only the overlapping AAC frame to be removed from the final PES")
	}
	if !bytes.Equal(payload, original) {
		t.Fatal("original payload was modified")
	}
}

func TestTrimLoopAudioTailLeavesUnsupportedPayloadsAlone(t *testing.T) {
	const startPTS = 126000
	for _, mode := range []string{"non-ADTS", "continued PES", "fits the loop"} {
		t.Run(mode, func(t *testing.T) {
			first := loopAudioPacket(0x101, startPTS, 1)
			last := loopAudioPacket(0x101, startPTS+1920, 3)
			duration := int64(4000)
			switch mode {
			case "non-ADTS":
				last[len(last)-3*13] = 0
			case "continued PES":
				start, _ := payloadOffset(last)
				last[start+5]++
			case "fits the loop":
				duration = 9000
			}
			payload := append(first, last...)
			if got := trimLoopAudioTail(payload, duration); !bytes.Equal(got, payload) {
				t.Fatal("unexpected modification to audio")
			}
		})
	}
}

func TestTrimLoopAudioTailDropsPESStartingAtOrAfterBoundary(t *testing.T) {
	const pid = 0x101
	const startPTS = 126000
	const duration = 1080000
	for _, delay := range []int64{0, 1920} {
		first := loopAudioPacket(pid, startPTS, 1)
		last := loopAudioPacket(pid, startPTS+duration+delay, 2)
		got := trimLoopAudioTail(append(first, last...), duration)
		packet := got[transportPacketSize:]
		if PID(packet) != pid || packet[3]&0x30 != 0x20 || packet[4] != 183 {
			t.Fatalf("overlapping PES at delay %d was not replaced by adaptation stuffing", delay)
		}
		if _, hasPayload := payloadOffset(packet); hasPayload {
			t.Fatal("adaptation-only packet still has payload")
		}
	}
}

func loopAudioPacket(pid uint16, pts int64, frames int) []byte {
	frame := []byte{0xff, 0xf1, 0x4c, 0x80, 0x01, 0xbf, 0xfc, 0x21, 0x10, 0x04, 0x60, 0x8c, 0x1c}
	packet := make([]byte, transportPacketSize)
	pesStart := len(packet) - 14 - frames*len(frame)
	copy(packet, []byte{0x47, 0x40 | byte(pid>>8), byte(pid), 0x30, byte(pesStart - 5), 0})
	for i := 6; i < pesStart; i++ {
		packet[i] = 0xff
	}
	pes := packet[pesStart:]
	copy(pes, []byte{0, 0, 1, 0xc0, 0, 0, 0x80, 0x80, 5, 0x20})
	binary.BigEndian.PutUint16(pes[4:], uint16(len(pes)-6))
	writePESTimestamp(pes[9:14], pts)
	for i := range frames {
		copy(pes[14+i*len(frame):], frame)
	}
	return packet
}
