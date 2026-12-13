package rtsp

import (
	"encoding/binary"
	"testing"
)

func TestRTPMuxRateCarriesFractionalTicksAndShortPackets(t *testing.T) {
	sender := NewRTPSender()
	sender.muxRate = 20_000_000
	var bytesSent int64
	for i := range 2000 {
		size := 1316
		if i%10 == 5 {
			size = 188
		}
		packet := sender.Packet(make([]byte, size))
		if got, want := binary.BigEndian.Uint32(packet[4:8]), uint32(bytesSent*8*90000/sender.muxRate); got != want {
			t.Fatalf("packet %d: timestamp %d, want %d", i, got, want)
		}
		bytesSent += int64(size)
	}
}

func TestRTPSenderSkipAdvancesSequenceAndTimestamp(t *testing.T) {
	sender := NewRTPSender()

	sender.Skip()

	if sender.sequence != 1 {
		t.Fatalf("sequence after skip: got %d want 1", sender.sequence)
	}
	if sender.timestamp != 90000/25 {
		t.Fatalf("timestamp after skip: got %d want %d", sender.timestamp, 90000/25)
	}
}
