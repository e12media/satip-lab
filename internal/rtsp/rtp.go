package rtsp

import (
	"encoding/binary"
	"net"
	"time"
)

const payloadTypeMP2T = 33

type RTPSender struct {
	sequence  uint16
	timestamp uint32
	ssrc      uint32
	interval  time.Duration
	muxRate   int64
	remainder int64
	rewrite   func([]byte, time.Time) []byte
}

func NewRTPSender() *RTPSender {
	return &RTPSender{ssrc: 0x73617470, interval: 10 * time.Millisecond}
}

func (r *RTPSender) prepare(chunk []byte, now time.Time) []byte {
	if r.rewrite != nil {
		return r.rewrite(chunk, now)
	}
	return chunk
}

func (r *RTPSender) Send(conn *net.UDPConn, dest *net.UDPAddr, mpegTsChunk []byte) error {
	packet := r.Packet(mpegTsChunk)
	_, err := conn.WriteToUDP(packet, dest)
	return err
}

func (r *RTPSender) Packet(mpegTsChunk []byte) []byte {
	packet := make([]byte, 12+len(mpegTsChunk))
	packet[0] = 0x80
	packet[1] = payloadTypeMP2T & 0x7F
	binary.BigEndian.PutUint16(packet[2:4], r.sequence)

	binary.BigEndian.PutUint32(packet[4:8], r.timestamp)

	binary.BigEndian.PutUint32(packet[8:12], r.ssrc)
	copy(packet[12:], mpegTsChunk)

	r.skipChunk(len(mpegTsChunk))
	return packet
}

func (r *RTPSender) Skip() {
	r.skipChunk(1316)
}

func (r *RTPSender) skipChunk(size int) {
	r.sequence++
	if r.muxRate == 0 {
		r.timestamp += 90000 / 25
		return
	}
	ticks := int64(size)*8*90000 + r.remainder
	r.timestamp += uint32(ticks / r.muxRate)
	r.remainder = ticks % r.muxRate
}

// Keep the fixed RTP packet cadence for legacy streams. At an explicit mux
// rate, account for a short chunk before starting the next packet.
func (r *RTPSender) packetDelay(size int) time.Duration {
	if size == 0 || r.muxRate == 0 {
		return r.interval
	}
	return time.Duration(int64(time.Second) * int64(size) * 8 / r.muxRate)
}
