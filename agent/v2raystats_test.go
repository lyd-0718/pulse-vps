package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func encodeTestVarint(v uint64) []byte {
	buf := make([]byte, binary.MaxVarintLen64)
	n := binary.PutUvarint(buf, v)
	return buf[:n]
}

func encodeTestStatMsg(name string, value int64) []byte {
	var msg []byte
	msg = append(msg, 0x0a) // field 1 string
	msg = append(msg, encodeTestVarint(uint64(len(name)))...)
	msg = append(msg, []byte(name)...)
	if value != 0 {
		msg = append(msg, 0x10) // field 2 int64
		msg = append(msg, encodeTestVarint(uint64(value))...)
	}
	return msg
}

func encodeTestQueryStatsResponseFrame(stats []v2rayStatEntry) []byte {
	var payload []byte
	for _, st := range stats {
		sm := encodeTestStatMsg(st.Name, st.Value)
		payload = append(payload, 0x0a) // repeated field 1
		payload = append(payload, encodeTestVarint(uint64(len(sm)))...)
		payload = append(payload, sm...)
	}
	frame := make([]byte, 5+len(payload))
	frame[0] = 0
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(payload)))
	copy(frame[5:], payload)
	return frame
}

func TestV2RayStatsQueryAndManagedFiltering(t *testing.T) {
	var sawReset bool
	mux := http.NewServeMux()
	mux.HandleFunc(v2rayQueryStatsPath, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if len(body) >= 7 && body[5] == 0x10 && body[6] == 0x01 {
			sawReset = true
		}
		w.Header().Set("Content-Type", "application/grpc")
		w.Header().Set("Trailer", "Grpc-Status")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(encodeTestQueryStatsResponseFrame([]v2rayStatEntry{
			{Name: "user>>>u_11223344>>>traffic>>>uplink", Value: 1200},
			{Name: "user>>>u_11223344>>>traffic>>>downlink", Value: 8800},
			{Name: "user>>>u_11223344_res>>>traffic>>>uplink", Value: 300},
			{Name: "user>>>u_11223344_res>>>traffic>>>downlink", Value: 4700},
			{Name: "user>>>in-socks>>>traffic>>>downlink", Value: 99999},
			{Name: "user>>>corp-ecs>>>traffic>>>downlink", Value: 88888},
			{Name: "inbound>>>anytls-443>>>traffic>>>downlink", Value: 77777},
		}))
		w.Header().Set("Grpc-Status", "0")
	})

	var protos http.Protocols
	protos.SetUnencryptedHTTP2(true)
	srv := &http.Server{Handler: mux, Protocols: &protos}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer srv.Close()
	go func() { _ = srv.Serve(ln) }()

	tc := NewTrafficCollector()
	tc.SetAddr(ln.Addr().String())
	if err := tc.PollNow(context.Background()); err != nil {
		t.Fatalf("PollNow failed: %v", err)
	}
	if !sawReset {
		t.Fatalf("expected reset=true in QueryStatsRequest")
	}

	batch := tc.NextBatch("run-test")
	if batch == nil {
		t.Fatalf("expected non-nil batch")
	}
	if batch.BatchID != "run-test-1" {
		t.Fatalf("unexpected batch id: %s", batch.BatchID)
	}
	if len(batch.Entries) != 1 {
		t.Fatalf("expected exactly 1 managed user entry (in-socks & corp-ecs ignored), got %+v", batch.Entries)
	}
	got := batch.Entries[0]
	if got.ProxyUser != "u_11223344" || got.StdUp != 1200 || got.StdDown != 8800 || got.ResUp != 300 || got.ResDown != 4700 {
		t.Fatalf("unexpected delta entry: %+v", got)
	}

	// Retry safety: without AckBatch, NextBatch returns the same in-flight batch.
	retry := tc.NextBatch("run-test")
	if retry == nil || retry.BatchID != batch.BatchID {
		t.Fatalf("expected same in-flight batch before ack, got %+v", retry)
	}
	tc.AckBatch(batch.BatchID)
	if tc.NextBatch("run-test") != nil {
		t.Fatalf("expected nil batch after ack with no new traffic")
	}
}

func TestApplyProxyUsersInjectsV2RayStatsExcludingStaticUsers(t *testing.T) {
	raw := sampleDmitConfig()
	resp := AgentProxyUsersResponse{
		InboundTag:       "anytls-443",
		ManageRes:        true,
		ResOutboundTag:   "socks-us-res",
		ResSniffAuthRule: true,
		StatsListen:      "127.0.0.1:10085",
		StdUsers:         []ProxyUserEntry{{Name: "u_aabbccdd", Password: "pw1"}},
		ResUsers:         []ProxyUserEntry{{Name: "u_aabbccdd_res", Password: "pw2"}},
	}
	patched, _, err := ApplyProxyUsersToJSON(raw, resp, "")
	if err != nil {
		t.Fatalf("ApplyProxyUsersToJSON failed: %v", err)
	}
	var doc struct {
		Experimental struct {
			V2RayAPI struct {
				Listen string `json:"listen"`
				Stats  struct {
					Enabled bool     `json:"enabled"`
					Users   []string `json:"users"`
				} `json:"stats"`
			} `json:"v2ray_api"`
		} `json:"experimental"`
	}
	if err := json.Unmarshal(patched, &doc); err != nil {
		t.Fatalf("unmarshal patched: %v", err)
	}
	if doc.Experimental.V2RayAPI.Listen != "127.0.0.1:10085" || !doc.Experimental.V2RayAPI.Stats.Enabled {
		t.Fatalf("unexpected v2ray_api config: %+v", doc.Experimental.V2RayAPI)
	}
	if len(doc.Experimental.V2RayAPI.Stats.Users) != 2 ||
		doc.Experimental.V2RayAPI.Stats.Users[0] != "u_aabbccdd" ||
		doc.Experimental.V2RayAPI.Stats.Users[1] != "u_aabbccdd_res" {
		t.Fatalf("expected only managed users in stats.users (no static users), got %+v", doc.Experimental.V2RayAPI.Stats.Users)
	}
}

func TestQueryV2RayStats_ContentTypeAndSizeLimit(t *testing.T) {
	mux := http.NewServeMux()
	mode := "html"
	mux.HandleFunc(v2rayQueryStatsPath, func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>not grpc</html>"))
		case "oversized":
			w.Header().Set("Content-Type", "application/grpc")
			w.Header().Set("Trailer", "Grpc-Status")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(bytes.Repeat([]byte("A"), maxV2RayStatsResponseBytes+128))
			w.Header().Set("Grpc-Status", "0")
		case "grpc_err":
			w.Header().Set("Content-Type", "application/grpc+proto")
			w.Header().Set("Trailer", "Grpc-Status, Grpc-Message")
			w.WriteHeader(http.StatusOK)
			w.Header().Set("Grpc-Status", "13")
			w.Header().Set("Grpc-Message", "internal stats error")
		}
	})

	var protos http.Protocols
	protos.SetUnencryptedHTTP2(true)
	srv := &http.Server{Handler: mux, Protocols: &protos}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer srv.Close()
	go func() { _ = srv.Serve(ln) }()

	client := newH2CClient(4 * time.Second)

	// 1. Plain HTTP 200 without application/grpc Content-Type MUST error (never return nil, nil)
	mode = "html"
	if _, err := QueryV2RayStats(context.Background(), client, ln.Addr().String(), true); err == nil || !strings.Contains(err.Error(), "content-type") {
		t.Fatalf("expected content-type error for non-grpc response, got: %v", err)
	}

	// 2. Response exceeding 4 MiB MUST return explicit size-limit error
	mode = "oversized"
	if _, err := QueryV2RayStats(context.Background(), client, ln.Addr().String(), true); err == nil || !strings.Contains(err.Error(), "exceeded") {
		t.Fatalf("expected size-limit error for oversized response, got: %v", err)
	}

	// 3. Non-zero Grpc-Status in Trailer with application/grpc+proto MUST error
	mode = "grpc_err"
	if _, err := QueryV2RayStats(context.Background(), client, ln.Addr().String(), true); err == nil || !strings.Contains(err.Error(), "status=13") {
		t.Fatalf("expected grpc status=13 error, got: %v", err)
	}
}

func TestTrafficCollector_ShutdownFlushPersistAndReloadReusingBatchID(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "nested", "traffic-state.json")

	tc1 := NewTrafficCollector()
	tc1.SetStatePath(statePath)
	tc1.mu.Lock()
	tc1.mergeEntriesLocked([]v2rayStatEntry{
		{Name: "user>>>u_11223344>>>traffic>>>downlink", Value: 5000},
	})
	tc1.mu.Unlock()

	// Create inFlight batch "run-old-1", then accumulate more traffic while server is unreachable
	b1 := tc1.NextBatch("run-old")
	if b1 == nil || b1.BatchID != "run-old-1" {
		t.Fatalf("unexpected initial batch: %+v", b1)
	}
	tc1.mu.Lock()
	tc1.mergeEntriesLocked([]v2rayStatEntry{
		{Name: "user>>>u_55667788>>>traffic>>>uplink", Value: 7000},
	})
	tc1.mu.Unlock()

	// Shutdown flush fails (server unreachable) -> must persist both inFlight and accum with mode 0600
	pushAttempts := 0
	if err := flushTrafficOnShutdown(tc1, func(ctx context.Context) error {
		pushAttempts++
		if ctx.Err() != nil {
			t.Fatalf("flush context must be fresh and uncancelled")
		}
		return errors.New("server temporarily unreachable")
	}); err != nil {
		t.Fatalf("flushTrafficOnShutdown persist failed: %v", err)
	}
	if pushAttempts != 1 {
		t.Fatalf("expected 1 failed push attempt before persisting, got %d", pushAttempts)
	}

	info, err := os.Stat(statePath)
	if err != nil {
		t.Fatalf("expected state file to be written: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected state file mode 0600, got %o", info.Mode().Perm())
	}

	// Simulate agent restart: brand-new TrafficCollector loads state and MUST reuse BatchID "run-old-1"
	tc2 := NewTrafficCollector()
	tc2.SetStatePath(statePath)
	if err := tc2.LoadState(); err != nil {
		t.Fatalf("LoadState failed: %v", err)
	}
	reloaded1 := tc2.NextBatch("run-new")
	if reloaded1 == nil || reloaded1.BatchID != "run-old-1" || len(reloaded1.Entries) != 1 || reloaded1.Entries[0].StdDown != 5000 {
		t.Fatalf("expected reloaded inFlight reusing BatchID run-old-1, got: %+v", reloaded1)
	}

	// Ack first batch -> second batch delivers previously accumulated bytes
	tc2.AckBatch("run-old-1")
	reloaded2 := tc2.NextBatch("run-new")
	if reloaded2 == nil || reloaded2.BatchID != "run-new-2" || len(reloaded2.Entries) != 1 || reloaded2.Entries[0].ProxyUser != "u_55667788" || reloaded2.Entries[0].StdUp != 7000 {
		t.Fatalf("expected second batch from persisted accum with seq 2, got: %+v", reloaded2)
	}

	// Ack second batch -> all persisted traffic drained, state file must be cleaned up!
	tc2.AckBatch(reloaded2.BatchID)
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Fatalf("expected state file to be removed after all persisted traffic acked, err=%v", err)
	}

	// Case 2: Graceful shutdown when server IS reachable flushes BOTH inFlight and accum and leaves no state file
	tc3 := NewTrafficCollector()
	tc3.SetStatePath(statePath)
	tc3.mu.Lock()
	tc3.mergeEntriesLocked([]v2rayStatEntry{{Name: "user>>>u_11223344>>>traffic>>>downlink", Value: 100}})
	tc3.mu.Unlock()
	_ = tc3.NextBatch("run-ok")
	tc3.mu.Lock()
	tc3.mergeEntriesLocked([]v2rayStatEntry{{Name: "user>>>u_55667788>>>traffic>>>downlink", Value: 200}})
	tc3.mu.Unlock()

	var flushedIDs []string
	if err := flushTrafficOnShutdown(tc3, func(ctx context.Context) error {
		b := tc3.NextBatch("run-ok")
		if b != nil {
			flushedIDs = append(flushedIDs, b.BatchID)
			tc3.AckBatch(b.BatchID)
		}
		return nil
	}); err != nil {
		t.Fatalf("graceful flush failed: %v", err)
	}
	if len(flushedIDs) != 2 || tc3.HasPending() {
		t.Fatalf("expected both inFlight and accum to flush on SIGTERM, flushed=%v pending=%v", flushedIDs, tc3.HasPending())
	}
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Fatalf("expected no leftover state file when shutdown flush succeeded, err=%v", err)
	}
}
