package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"testing"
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
