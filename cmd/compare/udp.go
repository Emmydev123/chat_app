package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// ImpairmentConfig controls packet drop, reordering delay, and duplication in the UDP proxy.
type ImpairmentConfig struct {
	Seed         uint64
	DropRate     float64
	ReorderRate  float64
	ReorderDelay time.Duration
	DupRate      float64
}

// UDPProxy forwards UDP datagrams from a listening socket to a target socket with controlled impairment.
type UDPProxy struct {
	inConn  *net.UDPConn
	outConn *net.UDPConn
	cfg     ImpairmentConfig
	rng     *rand.Rand
	rngMu   sync.Mutex
	wg      sync.WaitGroup
	closed  atomic.Bool

	forwarded  atomic.Int64
	dropped    atomic.Int64
	reordered  atomic.Int64
	duplicated atomic.Int64
}

// StartUDPImpairmentProxy starts a UDP-to-UDP forwarder applying configured packet loss and reordering.
func StartUDPImpairmentProxy(listenAddr, targetAddr string, cfg ImpairmentConfig) (*UDPProxy, error) {
	laddr, err := net.ResolveUDPAddr("udp", listenAddr)
	if err != nil {
		return nil, fmt.Errorf("resolve proxy listen addr: %w", err)
	}
	inConn, err := net.ListenUDP("udp", laddr)
	if err != nil {
		return nil, fmt.Errorf("listen udp proxy: %w", err)
	}

	raddr, err := net.ResolveUDPAddr("udp", targetAddr)
	if err != nil {
		_ = inConn.Close()
		return nil, fmt.Errorf("resolve proxy target addr: %w", err)
	}
	outConn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		_ = inConn.Close()
		return nil, fmt.Errorf("dial udp proxy target: %w", err)
	}

	seed := cfg.Seed
	if seed == 0 {
		seed = 42
	}
	p := &UDPProxy{
		inConn:  inConn,
		outConn: outConn,
		cfg:     cfg,
		rng:     rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)),
	}

	p.wg.Add(1)
	go p.serve()
	return p, nil
}

// Addr returns the local address the proxy is listening on.
func (p *UDPProxy) Addr() string {
	return p.inConn.LocalAddr().String()
}

// Stats returns forwarded, dropped, reordered, and duplicated packet counts.
func (p *UDPProxy) Stats() (forwarded, dropped, reordered, duplicated int) {
	return int(p.forwarded.Load()), int(p.dropped.Load()), int(p.reordered.Load()), int(p.duplicated.Load())
}

// Close stops the proxy and waits for any delayed packets in flight to finish.
func (p *UDPProxy) Close() {
	p.closed.Store(true)
	_ = p.inConn.Close()
	p.wg.Wait()
	_ = p.outConn.Close()
}

func (p *UDPProxy) nextFloat() float64 {
	p.rngMu.Lock()
	defer p.rngMu.Unlock()
	return p.rng.Float64()
}

func (p *UDPProxy) serve() {
	defer p.wg.Done()
	buf := make([]byte, 65535)

	for {
		n, _, err := p.inConn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		pkt := make([]byte, n)
		copy(pkt, buf[:n])

		if p.nextFloat() < p.cfg.DropRate {
			p.dropped.Add(1)
			continue
		}

		// Optionally duplicate datagram to demonstrate UDP's lack of deduplication.
		if p.cfg.DupRate > 0 && p.nextFloat() < p.cfg.DupRate {
			p.duplicated.Add(1)
			p.forwarded.Add(1)
			_, _ = p.outConn.Write(pkt)
		}

		// Optionally delay this datagram so subsequent datagrams overtake it (out-of-order delivery).
		if p.cfg.ReorderRate > 0 && p.nextFloat() < p.cfg.ReorderRate {
			p.reordered.Add(1)
			delay := p.cfg.ReorderDelay
			if delay <= 0 {
				delay = 15 * time.Millisecond
			}
			p.wg.Add(1)
			go func(data []byte, wait time.Duration) {
				defer p.wg.Done()
				time.Sleep(wait)
				if !p.closed.Load() {
					if _, err := p.outConn.Write(data); err == nil {
						p.forwarded.Add(1)
					}
				}
			}(pkt, delay)
			continue
		}

		if _, err := p.outConn.Write(pkt); err == nil {
			p.forwarded.Add(1)
		}
	}
}

// ReceiveUDP reads numbered UDP datagrams from conn until expected packets arrive or idleTimeout elapses.
func ReceiveUDP(conn *net.UDPConn, expected int, idleTimeout time.Duration, epoch time.Time, scenario, recovery string) (Summary, error) {
	tracker := NewTracker(expected, epoch)
	buf := make([]byte, 65535)
	start := time.Now()
	firstPacket := false

	for {
		deadline := 5 * time.Second
		if firstPacket {
			deadline = idleTimeout
		}
		_ = conn.SetReadDeadline(time.Now().Add(deadline))

		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				break
			}
			return Summary{}, fmt.Errorf("read udp: %w", err)
		}

		var msg WireMessage
		if err := json.Unmarshal(buf[:n], &msg); err != nil {
			continue
		}
		if !firstPacket {
			firstPacket = true
			start = time.Now()
		}
		if count := tracker.Record(msg); expected > 0 && count >= expected {
			break
		}
	}

	return tracker.Summarize("UDP", scenario, recovery, expected, time.Since(start)), nil
}

// SendUDP sends count numbered UDP datagrams to targetAddr with the given inter-packet interval.
func SendUDP(targetAddr string, count int, interval time.Duration, payloadBytes int, epoch time.Time) (int, error) {
	raddr, err := net.ResolveUDPAddr("udp", targetAddr)
	if err != nil {
		return 0, fmt.Errorf("resolve udp target: %w", err)
	}
	conn, err := net.DialUDP("udp", nil, raddr)
	if err != nil {
		return 0, fmt.Errorf("dial udp: %w", err)
	}
	defer conn.Close()

	sent := 0
	for seq := 1; seq <= count; seq++ {
		data, err := EncodeMessage(seq, payloadBytes, epoch)
		if err != nil {
			return sent, err
		}
		if _, err := conn.Write(data); err != nil {
			return sent, fmt.Errorf("write udp seq %d: %w", seq, err)
		}
		sent++
		if interval > 0 && seq < count {
			time.Sleep(interval)
		}
	}
	return sent, nil
}

