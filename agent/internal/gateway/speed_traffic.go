package gateway

import (
	"context"
	"net"
	"sync/atomic"
)

type dialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// TrafficMeter counts what a speed test really moves through its own sockets: TLS and
// HTTP overhead, warm-up, abandoned chunks and failed servers included. Interface
// counters would also contain other devices. TCP/IP headers are not included.
type TrafficMeter struct {
	received, sent atomic.Int64
}

func (m *TrafficMeter) Received() int64 { return m.received.Load() }
func (m *TrafficMeter) Sent() int64     { return m.sent.Load() }

func (m *TrafficMeter) wrap(dial dialFunc) dialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return &meteredConn{Conn: conn, meter: m}, nil
	}
}

type meteredConn struct {
	net.Conn
	meter *TrafficMeter
}

func (c *meteredConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.meter.received.Add(int64(n))
	return n, err
}

func (c *meteredConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	c.meter.sent.Add(int64(n))
	return n, err
}
