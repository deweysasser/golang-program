package stats

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

const (
	// statsdMaxPacket keeps a packet within a typical Ethernet MTU.
	statsdMaxPacket = 1432
	// statsdFlushInterval bounds how long a measurement waits in the buffer.
	statsdFlushInterval = time.Second
	// statsdDialTimeout bounds resolving the StatsD host, so a stalled DNS lookup
	// can't hold up the program's start.
	statsdDialTimeout = 5 * time.Second
)

// statsdSink buffers StatsD lines and sends them over UDP when the buffer is full,
// every statsdFlushInterval, and on close. Tags use the DogStatsD extension
// (|#key:value), which Datadog, Telegraf and prometheus/statsd_exporter accept.
type statsdSink struct {
	prefix string
	conn   net.Conn

	mu         sync.Mutex
	buf        []byte
	warnedLong bool // a too-long line was dropped and reported

	done chan struct{}
	wg   sync.WaitGroup
}

// newStatsD resolves addr and connects (UDP has no handshake). ctx, and
// statsdDialTimeout, bound the lookup.
func newStatsD(ctx context.Context, addr, prefix string) (*statsdSink, error) {
	conn, err := (&net.Dialer{Timeout: statsdDialTimeout}).DialContext(ctx, "udp", addr)
	if err != nil {
		return nil, fmt.Errorf("statsd: %w", err)
	}
	s := &statsdSink{prefix: prefix, conn: conn, done: make(chan struct{})}
	s.wg.Go(s.flushLoop)
	return s, nil
}

func (s *statsdSink) flushLoop() {
	t := time.NewTicker(statsdFlushInterval)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			s.mu.Lock()
			s.flushLocked()
			s.mu.Unlock()
		case <-s.done:
			return
		}
	}
}

func (s *statsdSink) count(name string, n int64, tags []Tag) {
	s.write(name, strconv.FormatInt(n, 10), "c", tags)
}

func (s *statsdSink) gauge(name string, v float64, tags []Tag) {
	// A gauge value with a sign is a relative change in StatsD; reset to 0 first
	// so a negative value is set, not subtracted.
	if v < 0 {
		s.write(name, "0", "g", tags)
	}
	s.write(name, formatFloat(v), "g", tags)
}

func (s *statsdSink) observe(name string, v float64, tags []Tag) {
	s.write(name, formatFloat(v), "h", tags)
}

func (s *statsdSink) write(name, value, kind string, tags []Tag) {
	var line strings.Builder
	line.WriteString(statsdName(join(s.prefix, ".", name)))
	line.WriteByte(':')
	line.WriteString(value)
	line.WriteByte('|')
	line.WriteString(kind)
	for i, t := range tags {
		if i == 0 {
			line.WriteString("|#")
		} else {
			line.WriteByte(',')
		}
		line.WriteString(statsdName(t.Key))
		line.WriteByte(':')
		line.WriteString(statsdName(t.Value))
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// A packet can only be split between lines, so a line that can't fit in one is
	// dropped rather than sent as a datagram the network may refuse.
	if line.Len() > statsdMaxPacket {
		if !s.warnedLong {
			s.warnedLong = true
			log.Warn().Str("metric", name[:min(len(name), 64)]).Int("bytes", line.Len()).
				Msg("Dropping StatsD measurement too long for one packet")
		}
		return
	}
	if len(s.buf) > 0 && len(s.buf)+1+line.Len() > statsdMaxPacket {
		s.flushLocked()
	}
	if len(s.buf) > 0 {
		s.buf = append(s.buf, '\n')
	}
	s.buf = append(s.buf, line.String()...)
}

// flushLocked sends the buffer. UDP send errors (no listener yet, for example) are
// dropped: metrics must never fail or block the program.
func (s *statsdSink) flushLocked() {
	if len(s.buf) == 0 {
		return
	}
	_, _ = s.conn.Write(s.buf)
	s.buf = s.buf[:0]
}

func (s *statsdSink) close(context.Context) error {
	close(s.done)
	s.wg.Wait()
	s.mu.Lock()
	s.flushLocked()
	s.mu.Unlock()
	return s.conn.Close()
}

// statsdName replaces the characters that delimit StatsD fields and tags.
func statsdName(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ':', '|', '@', '#', ',', '\n', ' ':
			return '_'
		}
		return r
	}, s)
}

func formatFloat(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
