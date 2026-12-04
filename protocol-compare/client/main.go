package main

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

func main() {
	host := flag.String("host", "127.0.0.1", "server IP or hostname")
	udpPort := flag.String("udp", "9000", "UDP port")
	tcpPort := flag.String("tcp", "9001", "TCP port")
	proto := flag.String("proto", "both", "udp, tcp, or both")
	count := flag.Int("count", 100, "messages to send")
	interval := flag.Duration("interval", 20*time.Millisecond, "delay between sends")
	timeout := flag.Duration("timeout", 3*time.Second, "wait time after last send")
	flag.Parse()

	if *proto == "udp" || *proto == "both" {
		runTest("udp", net.JoinHostPort(*host, *udpPort), *count, *interval, *timeout)
	}
	if *proto == "tcp" || *proto == "both" {
		runTest("tcp", net.JoinHostPort(*host, *tcpPort), *count, *interval, *timeout)
	}
}

func runTest(proto, addr string, count int, interval, timeout time.Duration) {
	conn, err := net.DialTimeout(proto, addr, 5*time.Second)
	if err != nil {
		log.Fatalf("[%s] connect failed: %v", strings.ToUpper(proto), err)
	}
	defer conn.Close()

	sentAt := make([]time.Time, count+1)
	seen := make(map[int]bool, count)
	var rtts []time.Duration
	outOfOrder, maxSeq := 0, 0

	start := time.Now()
	lastRecv := start
	doneSending := make(chan struct{})

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		reader := bufio.NewReader(conn)
		buf := make([]byte, 1024)

		for {
			if isDone(doneSending) {
				_ = conn.SetReadDeadline(time.Now().Add(timeout))
			} else {
				_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
			}

			var text string
			if proto == "udp" {
				n, err := conn.Read(buf)
				if err != nil {
					if isDone(doneSending) {
						return
					}
					continue
				}
				text = string(buf[:n])
			} else {
				line, err := reader.ReadString('\n')
				if err != nil {
					if isDone(doneSending) {
						return
					}
					continue
				}
				text = line
			}

			seq, err := strconv.Atoi(strings.TrimSpace(text))
			if err != nil || seq < 1 || seq > count || seen[seq] {
				continue
			}

			now := time.Now()
			lastRecv = now
			seen[seq] = true
			if seq < maxSeq {
				outOfOrder++
			} else {
				maxSeq = seq
			}
			rtts = append(rtts, now.Sub(sentAt[seq]))
			if len(seen) == count {
				return
			}
		}
	}()

	for seq := 1; seq <= count; seq++ {
		sentAt[seq] = time.Now()
		_, _ = fmt.Fprintf(conn, "%d\n", seq)
		if seq < count {
			time.Sleep(interval)
		}
	}
	close(doneSending)
	wg.Wait()

	printSummary(proto, addr, count, len(seen), outOfOrder, lastRecv.Sub(start), rtts)
}

func isDone(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func printSummary(proto, addr string, sent, recv, outOfOrder int, span time.Duration, rtts []time.Duration) {
	lost := sent - recv
	fmt.Printf("\n=== %s (%s) ===\n", strings.ToUpper(proto), addr)
	fmt.Printf("Received: %d/%d (lost: %d / %.1f%%) | Out-of-order: %d | Span: %s\n",
		recv, sent, lost, float64(lost)/float64(sent)*100, outOfOrder, span.Round(time.Millisecond))

	if len(rtts) == 0 {
		fmt.Println("RTT: no replies received")
		return
	}
	slices.Sort(rtts)
	p := func(pct float64) float64 {
		i := int(float64(len(rtts)-1) * pct)
		return float64(rtts[i].Microseconds()) / 1000.0
	}
	fmt.Printf("RTT (ms): min=%.2f  p50=%.2f  p95=%.2f  max=%.2f\n", p(0), p(0.50), p(0.95), p(1))
}
