package main

import (
	"testing"
)

func TestOutOfOrderAndRebootTrafficAccounting(t *testing.T) {
	store := newTestStore(t)
	t0 := cst(t, "2026-12-01 12:18:00")

	tokenHash := HashToken("test-us-res-token")
	_, err := store.db.Exec(
		`INSERT INTO nodes (
			id, name, token_hash, traffic_limit_gb, traffic_mode, traffic_unit_base,
			traffic_reset_day, traffic_cycle_key, traffic_rx_cycle, traffic_tx_cycle,
			last_raw_rx, last_raw_tx, uptime, last_seen_at, created_at
		) VALUES (?, ?, ?, 2000, 'both', 1024, 23, '2026-11', ?, ?, ?, ?, ?, ?, ?)`,
		"us-res", "AaITR-Verizon家宽", tokenHash,
		int64(272_500_000_000), int64(269_500_000_000),
		int64(272_500_000_000), int64(269_500_000_000),
		int64(668_000), t0, t0,
	)
	if err != nil {
		t.Fatalf("insert test node: %v", err)
	}

	// 1. Newer v1.1.0 report (no bootId/seq) after a TCP stall arrives first (+10 MB Rx/Tx, uptime +8s).
	ok, err := store.handleAgentReportAt(tokenHash, "", AgentReportPayload{
		Uptime:     668_008,
		NetRxTotal: 272_510_000_000,
		NetTxTotal: 269_510_000_000,
	}, "47.181.26.23", t0+8_000)
	if err != nil || !ok {
		t.Fatalf("newer report failed: ok=%v err=%v", ok, err)
	}

	// 2. Stalled older report from 6s earlier arrives 5ms later (smaller rawRx/rawTx & older uptime).
	// Previously this tripped `rawRx < lastRawRx -> deltaRx = rawRx` and added +272.5 GB!
	ok, err = store.handleAgentReportAt(tokenHash, "", AgentReportPayload{
		Uptime:     668_002,
		NetRxTotal: 272_502_000_000,
		NetTxTotal: 269_502_000_000,
	}, "47.181.26.23", t0+8_005)
	if err != nil || !ok {
		t.Fatalf("stale report failed: ok=%v err=%v", ok, err)
	}

	// 3. Same-second out-of-order report (identical integer uptime, slightly smaller byte counter).
	ok, err = store.handleAgentReportAt(tokenHash, "", AgentReportPayload{
		Uptime:     668_008,
		NetRxTotal: 272_509_500_000,
		NetTxTotal: 269_509_500_000,
	}, "47.181.26.23", t0+8_010)
	if err != nil || !ok {
		t.Fatalf("same-sec out-of-order report failed: ok=%v err=%v", ok, err)
	}

	// 4. Transient zero counter read while host is still up.
	ok, err = store.handleAgentReportAt(tokenHash, "", AgentReportPayload{
		Uptime:     668_010,
		NetRxTotal: 0,
		NetTxTotal: 0,
	}, "47.181.26.23", t0+10_000)
	if err != nil || !ok {
		t.Fatalf("zero counter report failed: ok=%v err=%v", ok, err)
	}

	node, err := store.GetNodeByID("us-res")
	if err != nil || node == nil {
		t.Fatalf("get node: %v", err)
	}
	if node.trafficRxCycle != 272_510_000_000 || node.trafficTxCycle != 269_510_000_000 {
		t.Fatalf("cycle traffic inflated: rx=%d tx=%d", node.trafficRxCycle, node.trafficTxCycle)
	}
	if node.lastRawRx != 272_510_000_000 || node.lastRawTx != 269_510_000_000 {
		t.Fatalf("high-water raw counters regressed: lastRx=%d lastTx=%d", node.lastRawRx, node.lastRawTx)
	}

	// 5. Genuine OS reboot 30 seconds later: uptime resets to 12s, new NIC counters start at 4 MB / 3 MB.
	ok, err = store.handleAgentReportAt(tokenHash, "", AgentReportPayload{
		BootID:     "boot-after-reboot",
		RunID:      "run-1",
		Seq:        1,
		Uptime:     12,
		NetRxTotal: 4_000_000,
		NetTxTotal: 3_000_000,
	}, "47.181.26.23", t0+40_000)
	if err != nil || !ok {
		t.Fatalf("post-reboot report failed: ok=%v err=%v", ok, err)
	}

	node, _ = store.GetNodeByID("us-res")
	if node.trafficRxCycle != 272_514_000_000 || node.trafficTxCycle != 269_513_000_000 {
		t.Fatalf("post-reboot delta wrong: rx=%d tx=%d", node.trafficRxCycle, node.trafficTxCycle)
	}

	// 6. v1.1.1+ exact sequence check even immediately after boot (uptime 14s vs delayed seq=1 at 12s).
	_, _ = store.handleAgentReportAt(tokenHash, "", AgentReportPayload{
		BootID:     "boot-after-reboot",
		RunID:      "run-1",
		Seq:        3,
		Uptime:     16,
		NetRxTotal: 9_000_000,
		NetTxTotal: 7_000_000,
	}, "47.181.26.23", t0+44_000)
	_, _ = store.handleAgentReportAt(tokenHash, "", AgentReportPayload{
		BootID:     "boot-after-reboot",
		RunID:      "run-1",
		Seq:        2,
		Uptime:     14,
		NetRxTotal: 6_000_000,
		NetTxTotal: 5_000_000,
	}, "47.181.26.23", t0+44_005)

	node, _ = store.GetNodeByID("us-res")
	if node.trafficRxCycle != 272_519_000_000 || node.trafficTxCycle != 269_517_000_000 {
		t.Fatalf("seq guard failed right after boot: rx=%d tx=%d", node.trafficRxCycle, node.trafficTxCycle)
	}
}
