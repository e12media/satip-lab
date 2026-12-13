package rtsp

import (
	"bytes"

	"github.com/e12media/satip-lab/internal/lab"
)

// Immutable after publication. A nil pointer passes the whole service through.
type pidSet [8192]bool

func (s *session) setPIDs(state lab.Session) {
	if state.PIDsAll {
		s.pids.Store(nil)
		return
	}
	allowed := new(pidSet)
	for _, pid := range state.PIDs {
		allowed[pid] = true
	}
	s.pids.Store(allowed)
}

// TimestampLoop owns and reuses the bytes. Only clone chunks needing stuffing.
// Replacing excluded packets keeps PCR timing and the original packet cadence.
func (allowed *pidSet) filter(src []byte) []byte {
	if allowed == nil {
		return src
	}
	var dst []byte
	for i := 0; i+188 <= len(src); i += 188 {
		pid := int(src[i+1]&31)<<8 | int(src[i+2])
		if pid == 8191 || allowed[pid] {
			continue
		}
		if dst == nil {
			dst = bytes.Clone(src)
		}
		copy(dst[i:i+188], nullTS[:])
	}
	if dst != nil {
		return dst
	}
	return src
}

var nullTS = func() (p [188]byte) {
	p[0], p[1], p[2], p[3] = 0x47, 0x1f, 0xff, 0x10
	for i := 4; i < len(p); i++ {
		p[i] = 0xff
	}
	return
}()
