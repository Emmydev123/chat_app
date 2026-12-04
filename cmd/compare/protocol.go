package main

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

// WireMessage is the numbered test message sent over both UDP and TCP.
type WireMessage struct {
	Seq     int    `json:"seq"`
	SentNs  int64  `json:"sent_ns"`
	Payload string `json:"payload"`
}

// EncodeMessage builds a JSON-encoded numbered message with a fixed-length payload.
func EncodeMessage(seq int, payloadBytes int, epoch time.Time) ([]byte, error) {
	padLen := max(payloadBytes, 8)
	body := fmt.Sprintf("msg-%04d-", seq)
	if len(body) < padLen {
		body += strings.Repeat("x", padLen-len(body))
	}
	msg := WireMessage{
		Seq:     seq,
		SentNs:  elapsedOrUnixNs(epoch),
		Payload: body,
	}
	return json.Marshal(msg)
}

func elapsedOrUnixNs(epoch time.Time) int64 {
	if epoch.IsZero() {
		return time.Now().UnixNano()
	}
	return time.Since(epoch).Nanoseconds()
}

// Summary holds aggregated delivery, ordering, and latency statistics for a run.
type Summary struct {
	Protocol        string
	Scenario        string
	Sent            int
	Received        int
	Unique          int
	Lost            int
	LossPercent     float64
	Duplicates      int
	InOrder         int
	OutOfOrder      int
	MissingSeqs     []int
	MinUs           float64
	MeanUs          float64
	P50Us           float64
	P95Us           float64
	P99Us           float64
	MaxUs           float64
	Recovery        string
	Elapsed         time.Duration
	ProxyForwarded  int
	ProxyDropped    int
	ProxyReordered  int
	ProxyDuplicated int
}

// Tracker records incoming numbered messages in a thread-safe way.
type Tracker struct {
	mu         sync.Mutex
	expected   int
	epoch      time.Time
	received   int
	seen       map[int]int
	duplicates int
	maxSeqSeen int
	inOrder    int
	outOfOrder int
	latencies  []float64
	recvOrder  []int
}

// NewTracker creates a Tracker expecting sequence numbers 1..expected.
func NewTracker(expected int, epoch time.Time) *Tracker {
	return &Tracker{
		expected: expected,
		epoch:    epoch,
		seen:     make(map[int]int, expected),
	}
}

// Record logs one received WireMessage and returns the total packets seen so far.
func (t *Tracker) Record(msg WireMessage) int {
	recvNs := elapsedOrUnixNs(t.epoch)
	latUs := float64(recvNs-msg.SentNs) / 1000.0
	if latUs < 0 {
		latUs = 0
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	t.received++
	t.seen[msg.Seq]++
	t.recvOrder = append(t.recvOrder, msg.Seq)
	t.latencies = append(t.latencies, latUs)

	if t.seen[msg.Seq] > 1 {
		t.duplicates++
	} else {
		if msg.Seq > t.maxSeqSeen {
			t.inOrder++
			t.maxSeqSeen = msg.Seq
		} else {
			t.outOfOrder++
		}
	}
	return t.received
}

// Summarize computes final delivery, ordering, and percentile latency metrics.
func (t *Tracker) Summarize(protocol, scenario, recovery string, sent int, elapsed time.Duration) Summary {
	t.mu.Lock()
	defer t.mu.Unlock()

	target := max(sent, t.expected)
	var missing []int
	for seq := 1; seq <= target; seq++ {
		if t.seen[seq] == 0 {
			missing = append(missing, seq)
		}
	}

	unique := len(t.seen)
	lost := len(missing)
	lossPct := 0.0
	if target > 0 {
		lossPct = (float64(lost) / float64(target)) * 100.0
	}

	minUs, meanUs, p50Us, p95Us, p99Us, maxUs := computeLatencyStats(t.latencies)

	return Summary{
		Protocol:    protocol,
		Scenario:    scenario,
		Sent:        target,
		Received:    t.received,
		Unique:      unique,
		Lost:        lost,
		LossPercent: lossPct,
		Duplicates:  t.duplicates,
		InOrder:     t.inOrder,
		OutOfOrder:  t.outOfOrder,
		MissingSeqs: missing,
		MinUs:       minUs,
		MeanUs:      meanUs,
		P50Us:       p50Us,
		P95Us:       p95Us,
		P99Us:       p99Us,
		MaxUs:       maxUs,
		Recovery:    recovery,
		Elapsed:     elapsed,
	}
}

func computeLatencyStats(samples []float64) (minVal, meanVal, p50, p95, p99, maxVal float64) {
	if len(samples) == 0 {
		return 0, 0, 0, 0, 0, 0
	}
	sorted := slices.Clone(samples)
	slices.Sort(sorted)

	sum := 0.0
	for _, v := range sorted {
		sum += v
	}
	minVal = sorted[0]
	maxVal = sorted[len(sorted)-1]
	meanVal = sum / float64(len(sorted))
	p50 = percentile(sorted, 0.50)
	p95 = percentile(sorted, 0.95)
	p99 = percentile(sorted, 0.99)
	return minVal, meanVal, p50, p95, p99, maxVal
}

func percentile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(q*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

// FormatSummary renders a detailed human-readable summary of a run.
func FormatSummary(s Summary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[%s | %s]\n", s.Protocol, s.Scenario)
	fmt.Fprintf(&b, "  Sent: %d | Received (total/unique): %d / %d | Lost: %d (%.2f%%) | Duplicates: %d\n",
		s.Sent, s.Received, s.Unique, s.Lost, s.LossPercent, s.Duplicates)
	fmt.Fprintf(&b, "  Order: in-order=%d, out-of-order=%d\n", s.InOrder, s.OutOfOrder)
	fmt.Fprintf(&b, "  Latency (us): min=%.1f, mean=%.1f, p50=%.1f, p95=%.1f, p99=%.1f, max=%.1f | Elapsed=%s\n",
		s.MinUs, s.MeanUs, s.P50Us, s.P95Us, s.P99Us, s.MaxUs, s.Elapsed.Round(time.Millisecond))
	fmt.Fprintf(&b, "  Observed recovery: %s\n", s.Recovery)
	if s.ProxyDropped > 0 || s.ProxyForwarded > 0 || s.ProxyReordered > 0 {
		fmt.Fprintf(&b, "  Impairment proxy stats: forwarded=%d, dropped=%d, reordered=%d, duplicated=%d\n",
			s.ProxyForwarded, s.ProxyDropped, s.ProxyReordered, s.ProxyDuplicated)
	}
	if len(s.MissingSeqs) > 0 {
		preview := s.MissingSeqs
		suffix := ""
		if len(preview) > 20 {
			preview = preview[:20]
			suffix = fmt.Sprintf(" ... (+%d more)", len(s.MissingSeqs)-20)
		}
		fmt.Fprintf(&b, "  Missing seqs: %v%s\n", preview, suffix)
	}
	return b.String()
}

