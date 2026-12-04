package main

import (
	"testing"
	"time"
)

func TestBaselineUDPAndTCPDeliverAtLeast100Messages(t *testing.T) {
	const count = 100

	udpSum, err := runUDPScenario(count, 500*time.Microsecond, 64, time.Second, nil, "test-udp-baseline", "none")
	if err != nil {
		t.Fatalf("runUDPScenario failed: %v", err)
	}
	if udpSum.Sent != count || udpSum.Unique != count || udpSum.Lost != 0 {
		t.Fatalf("unexpected UDP baseline counts: %+v", udpSum)
	}

	tcpSum, err := runTCPScenario(count, 500*time.Microsecond, 64, time.Second, true, "test-tcp-baseline")
	if err != nil {
		t.Fatalf("runTCPScenario failed: %v", err)
	}
	if tcpSum.Sent != count || tcpSum.Unique != count || tcpSum.Lost != 0 || tcpSum.OutOfOrder != 0 {
		t.Fatalf("unexpected TCP baseline counts: %+v", tcpSum)
	}
}

func TestUDPControlledLossAndReordering(t *testing.T) {
	const count = 100

	sum, err := runUDPScenario(count, 500*time.Microsecond, 64, time.Second, &ImpairmentConfig{
		Seed:         42,
		DropRate:     0.15,
		ReorderRate:  0.25,
		ReorderDelay: 10 * time.Millisecond,
	}, "test-udp-impaired", "none")
	if err != nil {
		t.Fatalf("runUDPScenario impaired failed: %v", err)
	}
	if sum.Lost == 0 {
		t.Fatalf("expected non-zero lost messages under 15%% drop rate, got %+v", sum)
	}
	if sum.ProxyDropped != sum.Lost {
		t.Fatalf("expected proxy dropped (%d) == receiver lost (%d)", sum.ProxyDropped, sum.Lost)
	}
	if sum.OutOfOrder == 0 {
		t.Fatalf("expected out-of-order deliveries under 25%% reorder rate, got %+v", sum)
	}
}

func TestTCPFramingAndFailureDemos(t *testing.T) {
	fRes, err := RunTCPFramingDemo(100, 32)
	if err != nil {
		t.Fatalf("RunTCPFramingDemo failed: %v", err)
	}
	if fRes.FramedMessagesDecoded != 100 {
		t.Fatalf("expected 100 framed messages decoded, got %d", fRes.FramedMessagesDecoded)
	}
	if fRes.UnframedReadCalls >= fRes.MessagesSent {
		t.Fatalf("expected TCP coalescing (read calls %d < messages sent %d)", fRes.UnframedReadCalls, fRes.MessagesSent)
	}

	failRes, err := RunTCPFailureDemo(200, 5)
	if err != nil {
		t.Fatalf("RunTCPFailureDemo failed: %v", err)
	}
	if failRes.ReceiverDelivered != 5 {
		t.Fatalf("expected receiver to stop at 5 delivered messages, got %d", failRes.ReceiverDelivered)
	}
	if failRes.SenderWriteSucceeded <= failRes.ReceiverDelivered {
		t.Fatalf("expected sender Write() to succeed beyond peer delivery (%d <= %d)", failRes.SenderWriteSucceeded, failRes.ReceiverDelivered)
	}
}

