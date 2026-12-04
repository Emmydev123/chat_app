package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"time"
)

func main() {
	mode := flag.String("mode", "benchmark", "Mode: benchmark, udp-receiver, udp-sender, udp-proxy, tcp-receiver, tcp-sender")
	listen := flag.String("listen", "127.0.0.1:9001", "Listen address for receiver or proxy modes")
	target := flag.String("target", "127.0.0.1:9001", "Target address for sender or proxy modes")
	count := flag.Int("count", 120, "Number of numbered messages to send (at least 100 recommended)")
	interval := flag.Duration("interval", 2*time.Millisecond, "Interval between sent messages")
	payload := flag.Int("payload", 64, "Minimum payload string length in bytes")
	timeout := flag.Duration("timeout", 1500*time.Millisecond, "Receiver idle timeout after last packet")
	dropRate := flag.Float64("drop", 0.10, "Controlled UDP packet drop rate (0.0 to 1.0)")
	reorderRate := flag.Float64("reorder", 0.20, "Controlled UDP packet reorder rate in impaired-reorder scenario")
	reorderDelay := flag.Duration("reorder-delay", 15*time.Millisecond, "Delay applied to reordered UDP packets")
	dupRate := flag.Float64("dup", 0.0, "Controlled UDP duplicate packet rate (0.0 to 1.0)")
	seed := flag.Uint64("seed", 42, "Deterministic PRNG seed for controlled UDP impairment")
	noDelay := flag.Bool("nodelay", true, "Set TCP_NODELAY on TCP sender")
	flag.Parse()

	switch *mode {
	case "benchmark":
		if err := runBenchmark(*count, *interval, *payload, *timeout, *dropRate, *reorderRate, *reorderDelay, *dupRate, *seed, *noDelay); err != nil {
			log.Fatalf("benchmark failed: %v", err)
		}
	case "udp-receiver":
		laddr, err := net.ResolveUDPAddr("udp", *listen)
		if err != nil {
			log.Fatal(err)
		}
		conn, err := net.ListenUDP("udp", laddr)
		if err != nil {
			log.Fatal(err)
		}
		defer conn.Close()
		log.Printf("UDP receiver listening on %s (expecting %d messages)", conn.LocalAddr(), *count)
		sum, err := ReceiveUDP(conn, *count, *timeout, time.Time{}, "Standalone UDP", "None (UDP transport performs no retransmission)")
		if err != nil {
			log.Fatal(err)
		}
		fmt.Print(FormatSummary(sum))
	case "udp-sender":
		sent, err := SendUDP(*target, *count, *interval, *payload, time.Time{})
		if err != nil {
			log.Fatalf("udp-sender sent %d before error: %v", sent, err)
		}
		log.Printf("UDP sender transmitted %d numbered datagrams to %s", sent, *target)
	case "udp-proxy":
		proxy, err := StartUDPImpairmentProxy(*listen, *target, ImpairmentConfig{
			Seed:         *seed,
			DropRate:     *dropRate,
			ReorderRate:  *reorderRate,
			ReorderDelay: *reorderDelay,
			DupRate:      *dupRate,
		})
		if err != nil {
			log.Fatal(err)
		}
		defer proxy.Close()
		log.Printf("UDP impairment proxy %s -> %s (drop=%.0f%%, reorder=%.0f%%, dup=%.0f%%, seed=%d)",
			proxy.Addr(), *target, *dropRate*100, *reorderRate*100, *dupRate*100, *seed)
		select {}
	case "tcp-receiver":
		ln, err := net.Listen("tcp", *listen)
		if err != nil {
			log.Fatal(err)
		}
		defer ln.Close()
		log.Printf("TCP framed receiver listening on %s (expecting %d messages)", ln.Addr(), *count)
		sum, err := ReceiveTCP(ln, *count, *timeout, time.Time{}, "Standalone TCP", "TCP ACKs + retransmissions active")
		if err != nil {
			log.Fatal(err)
		}
		fmt.Print(FormatSummary(sum))
	case "tcp-sender":
		sent, err := SendTCP(*target, *count, *interval, *payload, *noDelay, time.Time{})
		if err != nil {
			log.Fatalf("tcp-sender sent %d before error: %v", sent, err)
		}
		log.Printf("TCP sender transmitted %d framed messages to %s", sent, *target)
	default:
		log.Fatalf("unknown mode %q", *mode)
	}
}

func runBenchmark(count int, interval time.Duration, payload int, timeout time.Duration, dropRate, reorderRate float64, reorderDelay time.Duration, dupRate float64, seed uint64, noDelay bool) error {
	fmt.Printf("=== TCP vs UDP Comparison Benchmark (%d numbered messages per run, interval=%s, payload>=%dB) ===\n\n",
		count, interval, payload)

	// 1. Baseline UDP (0% injected loss)
	udpBase, err := runUDPScenario(count, interval, payload, timeout, nil, "Baseline (0% injected loss)", "None (best-effort; 0% loss on loopback)")
	if err != nil {
		return err
	}
	fmt.Println(FormatSummary(udpBase))

	// 2. Baseline TCP (0% injected loss, newline-framed)
	tcpBase, err := runTCPScenario(count, interval, payload, timeout, noDelay, "Baseline (0% injected loss, newline-framed)")
	if err != nil {
		return err
	}
	fmt.Println(FormatSummary(tcpBase))

	// 3. Controlled UDP Loss (e.g. 10% packet drop via UDP impairment proxy)
	udpDrop, err := runUDPScenario(count, interval, payload, timeout, &ImpairmentConfig{
		Seed:     seed,
		DropRate: dropRate,
	}, fmt.Sprintf("Controlled Loss (%.0f%% datagram drop)", dropRate*100),
		"None: dropped datagrams were permanently lost (no UDP ACK/retransmit)")
	if err != nil {
		return err
	}
	fmt.Println(FormatSummary(udpDrop))

	// 4. Controlled UDP Loss + Reordering (e.g. 10% drop + 20% reorder delay)
	udpDropReorder, err := runUDPScenario(count, interval, payload, timeout, &ImpairmentConfig{
		Seed:         seed + 1,
		DropRate:     dropRate,
		ReorderRate:  reorderRate,
		ReorderDelay: reorderDelay,
		DupRate:      dupRate,
	}, fmt.Sprintf("Controlled Loss + Reorder (%.0f%% drop, %.0f%% delayed %s)", dropRate*100, reorderRate*100, reorderDelay),
		"None: lost datagrams not recovered and delayed datagrams delivered out of order")
	if err != nil {
		return err
	}
	fmt.Println(FormatSummary(udpDropReorder))

	// 5. TCP Application-Level Framing Demonstration
	framingRes, err := RunTCPFramingDemo(count, payload)
	if err != nil {
		return err
	}
	fmt.Printf("[TCP Framing Demo | Back-to-back writes read in 512-byte raw chunks]\n")
	fmt.Printf("  Messages sent: %d | Raw recv() calls: %d | Total bytes: %d\n",
		framingRes.MessagesSent, framingRes.UnframedReadCalls, framingRes.UnframedTotalBytes)
	fmt.Printf("  Coalesced reads (>1 msg in one Read): %d | Split boundary detected: %v\n",
		framingRes.CoalescedReads, framingRes.SplitBoundaryDetected)
	fmt.Printf("  Messages recovered after newline framing: %d / %d\n\n",
		framingRes.FramedMessagesDecoded, framingRes.MessagesSent)

	// 6. TCP Connection Failure (Abrupt RST) Demonstration
	failureRes, err := RunTCPFailureDemo(200, 10)
	if err != nil {
		return err
	}
	fmt.Printf("[TCP Abrupt Failure Demo | Peer issues SO_LINGER=0 (TCP RST) after 10 messages]\n")
	fmt.Printf("  Attempted: %d | Sender Write() returned nil: %d | Peer app delivered: %d | Lost after Write() succeeded: %d\n",
		failureRes.AttemptedMessages, failureRes.SenderWriteSucceeded, failureRes.ReceiverDelivered, failureRes.LostAfterWriteSuccess)
	if failureRes.SenderError != "" {
		fmt.Printf("  Sender eventually failed with: %s\n", failureRes.SenderError)
	}
	return nil
}

func runUDPScenario(count int, interval time.Duration, payload int, timeout time.Duration, imp *ImpairmentConfig, scenario, recovery string) (Summary, error) {
	laddr, err := net.ResolveUDPAddr("udp", "127.0.0.1:0")
	if err != nil {
		return Summary{}, err
	}
	conn, err := net.ListenUDP("udp", laddr)
	if err != nil {
		return Summary{}, err
	}
	defer conn.Close()

	targetAddr := conn.LocalAddr().String()
	var proxy *UDPProxy
	if imp != nil {
		proxy, err = StartUDPImpairmentProxy("127.0.0.1:0", targetAddr, *imp)
		if err != nil {
			return Summary{}, err
		}
		targetAddr = proxy.Addr()
	}

	epoch := time.Now()
	type recvOut struct {
		sum Summary
		err error
	}
	ch := make(chan recvOut, 1)
	go func() {
		sum, err := ReceiveUDP(conn, count, timeout, epoch, scenario, recovery)
		ch <- recvOut{sum: sum, err: err}
	}()

	sent, err := SendUDP(targetAddr, count, interval, payload, epoch)
	if err != nil {
		if proxy != nil {
			proxy.Close()
		}
		return Summary{}, err
	}

	out := <-ch
	if proxy != nil {
		proxy.Close()
		fwd, drp, reo, dup := proxy.Stats()
		out.sum.ProxyForwarded = fwd
		out.sum.ProxyDropped = drp
		out.sum.ProxyReordered = reo
		out.sum.ProxyDuplicated = dup
	}
	out.sum.Sent = sent
	return out.sum, out.err
}

func runTCPScenario(count int, interval time.Duration, payload int, timeout time.Duration, noDelay bool, scenario string) (Summary, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return Summary{}, err
	}
	defer ln.Close()

	epoch := time.Now()
	type recvOut struct {
		sum Summary
		err error
	}
	ch := make(chan recvOut, 1)
	go func() {
		sum, err := ReceiveTCP(ln, count, timeout, epoch, scenario, "Kernel TCP stream (ACK/retransmission/reordering active; 0% loopback loss)")
		ch <- recvOut{sum: sum, err: err}
	}()

	sent, err := SendTCP(ln.Addr().String(), count, interval, payload, noDelay, epoch)
	if err != nil {
		return Summary{}, err
	}

	out := <-ch
	out.sum.Sent = sent
	return out.sum, out.err
}

