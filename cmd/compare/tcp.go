package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// ReceiveTCP accepts one TCP connection and reads newline-delimited WireMessages.
func ReceiveTCP(ln net.Listener, expected int, idleTimeout time.Duration, epoch time.Time, scenario, recovery string) (Summary, error) {
	conn, err := ln.Accept()
	if err != nil {
		return Summary{}, fmt.Errorf("accept tcp: %w", err)
	}
	defer conn.Close()

	tracker := NewTracker(expected, epoch)
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)

	start := time.Now()
	first := false
	for {
		_ = conn.SetReadDeadline(time.Now().Add(idleTimeout))
		if !scanner.Scan() {
			break
		}
		var msg WireMessage
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			continue
		}
		if !first {
			first = true
			start = time.Now()
		}
		if count := tracker.Record(msg); expected > 0 && count >= expected {
			break
		}
	}
	if err := scanner.Err(); err != nil {
		var ne net.Error
		if !errors.As(err, &ne) || !ne.Timeout() {
			return Summary{}, fmt.Errorf("scan tcp: %w", err)
		}
	}

	return tracker.Summarize("TCP", scenario, recovery, expected, time.Since(start)), nil
}

// SendTCP connects to targetAddr and sends count newline-framed WireMessages over TCP.
func SendTCP(targetAddr string, count int, interval time.Duration, payloadBytes int, noDelay bool, epoch time.Time) (int, error) {
	raddr, err := net.ResolveTCPAddr("tcp", targetAddr)
	if err != nil {
		return 0, fmt.Errorf("resolve tcp target: %w", err)
	}
	conn, err := net.DialTCP("tcp", nil, raddr)
	if err != nil {
		return 0, fmt.Errorf("dial tcp: %w", err)
	}
	defer conn.Close()

	_ = conn.SetNoDelay(noDelay)

	sent := 0
	for seq := 1; seq <= count; seq++ {
		data, err := EncodeMessage(seq, payloadBytes, epoch)
		if err != nil {
			return sent, err
		}
		frame := append(data, '\n')
		if _, err := conn.Write(frame); err != nil {
			return sent, fmt.Errorf("write tcp seq %d: %w", seq, err)
		}
		sent++
		if interval > 0 && seq < count {
			time.Sleep(interval)
		}
	}
	return sent, nil
}

// FramingDemoResult captures what happens when TCP messages are read without vs with framing.
type FramingDemoResult struct {
	MessagesSent          int
	UnframedReadCalls     int
	UnframedTotalBytes    int
	CoalescedReads        int
	SplitBoundaryDetected bool
	FramedMessagesDecoded int
}

// RunTCPFramingDemo sends count back-to-back JSON messages over TCP without delimiters and
// shows that raw Read() coalesces or splits messages, whereas newline framing recovers all count.
func RunTCPFramingDemo(count int, payloadBytes int) (FramingDemoResult, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return FramingDemoResult{}, err
	}
	defer ln.Close()

	res := FramingDemoResult{MessagesSent: count}
	done := make(chan error, 1)
	readyToRead := make(chan struct{})

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()

		// Wait until sender finishes writing so messages coalesce in the TCP receive buffer.
		<-readyToRead

		// Read in 512-byte raw chunks without framing to observe both coalescing and mid-message splits.
		buf := make([]byte, 512)
		var stream strings.Builder
		for {
			n, err := conn.Read(buf)
			if n > 0 {
				res.UnframedReadCalls++
				res.UnframedTotalBytes += n
				chunk := string(buf[:n])
				stream.WriteString(chunk)
				if strings.Count(chunk, "{") > 1 {
					res.CoalescedReads++
				}
				if !strings.HasSuffix(chunk, "\n") {
					res.SplitBoundaryDetected = true
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				done <- err
				return
			}
		}

		// Now apply application-level newline framing to the collected byte stream.
		scanner := bufio.NewScanner(strings.NewReader(stream.String()))
		for scanner.Scan() {
			var msg WireMessage
			if json.Unmarshal(scanner.Bytes(), &msg) == nil {
				res.FramedMessagesDecoded++
			}
		}
		done <- scanner.Err()
	}()

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		return FramingDemoResult{}, err
	}
	epoch := time.Now()
	for seq := 1; seq <= count; seq++ {
		data, err := EncodeMessage(seq, payloadBytes, epoch)
		if err != nil {
			_ = conn.Close()
			return FramingDemoResult{}, err
		}
		if _, err := conn.Write(append(data, '\n')); err != nil {
			_ = conn.Close()
			return FramingDemoResult{}, err
		}
	}
	_ = conn.Close()
	close(readyToRead)

	if err := <-done; err != nil {
		return FramingDemoResult{}, err
	}
	return res, nil
}

// FailureDemoResult shows that successful Write() calls into the local TCP send buffer
// do not guarantee peer application delivery when the connection abruptly fails (RST).
type FailureDemoResult struct {
	AttemptedMessages     int
	SenderWriteSucceeded  int
	ReceiverDelivered     int
	LostAfterWriteSuccess int
	SenderError           string
}

// RunTCPFailureDemo writes numbered messages rapidly and triggers an abrupt RST on the peer socket
// after killAfterRecv messages, measuring how many Write()-succeeded messages were never delivered.
func RunTCPFailureDemo(attempted int, killAfterRecv int) (FailureDemoResult, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return FailureDemoResult{}, err
	}
	defer ln.Close()

	var res FailureDemoResult
	res.AttemptedMessages = attempted

	recvDone := make(chan int, 1)
	readyToSend := make(chan struct{})

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			recvDone <- 0
			return
		}
		tcpConn, ok := conn.(*net.TCPConn)
		if ok {
			_ = tcpConn.SetReadBuffer(4096)
		}
		close(readyToSend)

		scanner := bufio.NewScanner(conn)
		delivered := 0
		for scanner.Scan() {
			delivered++
			if delivered >= killAfterRecv {
				// SO_LINGER=0 causes Close() to emit a TCP RST immediately, discarding unread/in-flight data.
				if ok {
					_ = tcpConn.SetLinger(0)
				}
				_ = conn.Close()
				break
			}
		}
		recvDone <- delivered
	}()

	raddr, err := net.ResolveTCPAddr("tcp", ln.Addr().String())
	if err != nil {
		return res, err
	}
	conn, err := net.DialTCP("tcp", nil, raddr)
	if err != nil {
		return res, err
	}
	_ = conn.SetNoDelay(true)

	<-readyToSend
	epoch := time.Now()
	for seq := 1; seq <= attempted; seq++ {
		data, err := EncodeMessage(seq, 256, epoch)
		if err != nil {
			break
		}
		if _, err := conn.Write(append(data, '\n')); err != nil {
			res.SenderError = err.Error()
			break
		}
		res.SenderWriteSucceeded++
	}

	res.ReceiverDelivered = <-recvDone
	_ = conn.Close()
	res.LostAfterWriteSuccess = max(res.SenderWriteSucceeded-res.ReceiverDelivered, 0)
	return res, nil
}

