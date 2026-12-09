package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// sing-box overrides StatsService_ServiceDesc.ServiceName in experimental/v2rayapi/stats.go:init()
// to "v2ray.core.app.stats.command.StatsService" for V2Ray compatibility.
const v2rayQueryStatsPath = "/v2ray.core.app.stats.command.StatsService/QueryStats"

type v2rayStatEntry struct {
	Name  string
	Value int64
}

func newH2CClient(timeout time.Duration) *http.Client {
	var protos http.Protocols
	protos.SetUnencryptedHTTP2(true)
	return &http.Client{
		Transport: &http.Transport{
			Protocols: &protos,
		},
		Timeout: timeout,
	}
}

// encodeQueryStatsRequest encodes sing-box experimental.v2rayapi.QueryStatsRequest:
//
//	message QueryStatsRequest { string pattern = 1; bool reset = 2; ... }
func encodeQueryStatsRequest(reset bool) []byte {
	var msg []byte
	if reset {
		msg = append(msg, 0x10, 0x01) // field 2 (varint): reset = true
	}
	frame := make([]byte, 5+len(msg))
	frame[0] = 0 // uncompressed
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(msg)))
	copy(frame[5:], msg)
	return frame
}

func readProtoVarint(b []byte) (uint64, int, error) {
	v, n := binary.Uvarint(b)
	if n <= 0 {
		return 0, 0, errors.New("invalid protobuf varint")
	}
	return v, n, nil
}

func skipProtoField(b []byte, wireType uint64) (int, error) {
	switch wireType {
	case 0: // varint
		_, n, err := readProtoVarint(b)
		return n, err
	case 1: // 64-bit
		if len(b) < 8 {
			return 0, io.ErrUnexpectedEOF
		}
		return 8, nil
	case 2: // length-delimited
		ln, n, err := readProtoVarint(b)
		if err != nil {
			return 0, err
		}
		if uint64(len(b)-n) < ln {
			return 0, io.ErrUnexpectedEOF
		}
		return n + int(ln), nil
	case 5: // 32-bit
		if len(b) < 4 {
			return 0, io.ErrUnexpectedEOF
		}
		return 4, nil
	default:
		return 0, fmt.Errorf("unsupported protobuf wire type %d", wireType)
	}
}

func decodeStatMessage(b []byte) (v2rayStatEntry, error) {
	var st v2rayStatEntry
	for len(b) > 0 {
		tag, n, err := readProtoVarint(b)
		if err != nil {
			return st, err
		}
		b = b[n:]
		fieldNum := tag >> 3
		wireType := tag & 0x7
		switch {
		case fieldNum == 1 && wireType == 2:
			ln, m, err := readProtoVarint(b)
			if err != nil {
				return st, err
			}
			b = b[m:]
			if uint64(len(b)) < ln {
				return st, io.ErrUnexpectedEOF
			}
			st.Name = string(b[:ln])
			b = b[ln:]
		case fieldNum == 2 && wireType == 0:
			v, m, err := readProtoVarint(b)
			if err != nil {
				return st, err
			}
			st.Value = int64(v)
			b = b[m:]
		default:
			skip, err := skipProtoField(b, wireType)
			if err != nil {
				return st, err
			}
			b = b[skip:]
		}
	}
	return st, nil
}

func decodeQueryStatsResponseFrame(frame []byte) ([]v2rayStatEntry, error) {
	if len(frame) == 0 {
		return nil, nil
	}
	if len(frame) < 5 {
		return nil, fmt.Errorf("truncated grpc frame (%d bytes)", len(frame))
	}
	if frame[0] != 0 {
		return nil, fmt.Errorf("compressed grpc frame not supported (flag=%d)", frame[0])
	}
	msgLen := int(binary.BigEndian.Uint32(frame[1:5]))
	if len(frame)-5 < msgLen {
		return nil, fmt.Errorf("incomplete grpc message (have=%d want=%d)", len(frame)-5, msgLen)
	}
	b := frame[5 : 5+msgLen]
	out := make([]v2rayStatEntry, 0)
	for len(b) > 0 {
		tag, n, err := readProtoVarint(b)
		if err != nil {
			return nil, err
		}
		b = b[n:]
		fieldNum := tag >> 3
		wireType := tag & 0x7
		if fieldNum == 1 && wireType == 2 {
			ln, m, err := readProtoVarint(b)
			if err != nil {
				return nil, err
			}
			b = b[m:]
			if uint64(len(b)) < ln {
				return nil, io.ErrUnexpectedEOF
			}
			st, err := decodeStatMessage(b[:ln])
			if err != nil {
				return nil, err
			}
			out = append(out, st)
			b = b[ln:]
		} else {
			skip, err := skipProtoField(b, wireType)
			if err != nil {
				return nil, err
			}
			b = b[skip:]
		}
	}
	return out, nil
}

// QueryV2RayStats queries sing-box's local experimental.v2rayapi.StatsService/QueryStats over h2c gRPC.
func QueryV2RayStats(ctx context.Context, client *http.Client, listenAddr string, reset bool) ([]v2rayStatEntry, error) {
	listenAddr = strings.TrimSpace(listenAddr)
	if listenAddr == "" {
		return nil, errors.New("empty v2ray_api listen address")
	}
	url := "http://" + listenAddr + v2rayQueryStatsPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(encodeQueryStatsRequest(reset)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("TE", "trailers")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("v2ray_api HTTP %d", resp.StatusCode)
	}
	grpcStatus := resp.Trailer.Get("Grpc-Status")
	if grpcStatus == "" {
		grpcStatus = resp.Header.Get("Grpc-Status")
	}
	if grpcStatus != "" && grpcStatus != "0" {
		msg := resp.Trailer.Get("Grpc-Message")
		if msg == "" {
			msg = resp.Header.Get("Grpc-Message")
		}
		return nil, fmt.Errorf("v2ray_api grpc status=%s msg=%s", grpcStatus, msg)
	}
	return decodeQueryStatsResponseFrame(body)
}

// parseManagedUserStat parses "user>>><name>>>>traffic>>>(uplink|downlink)" ONLY for
// managed per-member accounts (u_<8hex> and u_<8hex>_res). Static users such as
// in-socks or corp-ecs are intentionally excluded.
func parseManagedUserStat(statName string) (baseUser string, isRes bool, dir string, ok bool) {
	parts := strings.Split(statName, ">>>")
	if len(parts) != 4 || parts[0] != "user" || parts[2] != "traffic" {
		return "", false, "", false
	}
	if parts[3] != "uplink" && parts[3] != "downlink" {
		return "", false, "", false
	}
	uname := parts[1]
	if !reManagedAnyTLSUser.MatchString(uname) {
		return "", false, "", false
	}
	if strings.HasSuffix(uname, "_res") {
		return strings.TrimSuffix(uname, "_res"), true, parts[3], true
	}
	return uname, false, parts[3], true
}

func isLoopbackListenAddr(addr string) bool {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil || port == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// TrafficCollector polls sing-box v2ray_api stats with reset=true and buffers
// per-user byte deltas with retry-safe batch IDs for delivery to the Prism server.
type TrafficCollector struct {
	client *http.Client

	mu       sync.Mutex
	addr     string
	accum    map[string]*UserTrafficDelta
	inFlight *UserTrafficBatch
	batchSeq uint64
	lastErr  string
}

func NewTrafficCollector() *TrafficCollector {
	return &TrafficCollector{
		client: newH2CClient(4 * time.Second),
		accum:  make(map[string]*UserTrafficDelta),
	}
}

func (tc *TrafficCollector) SetAddr(addr string) {
	if tc == nil {
		return
	}
	addr = strings.TrimSpace(addr)
	if addr != "" && !isLoopbackListenAddr(addr) {
		return
	}
	tc.mu.Lock()
	tc.addr = addr
	tc.mu.Unlock()
}

func (tc *TrafficCollector) Addr() string {
	if tc == nil {
		return ""
	}
	tc.mu.Lock()
	defer tc.mu.Unlock()
	return tc.addr
}

func (tc *TrafficCollector) PollNow(ctx context.Context) error {
	if tc == nil {
		return nil
	}
	addr := tc.Addr()
	if addr == "" {
		return nil
	}
	qctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	entries, err := QueryV2RayStats(qctx, tc.client, addr, true)
	cancel()
	if err != nil {
		tc.mu.Lock()
		if tc.lastErr != err.Error() {
			tc.lastErr = err.Error()
			log.Printf("v2ray_api stats poll (%s) skipped: %v", addr, err)
		}
		tc.mu.Unlock()
		return err
	}

	tc.mu.Lock()
	defer tc.mu.Unlock()
	tc.lastErr = ""
	tc.mergeEntriesLocked(entries)
	return nil
}

func (tc *TrafficCollector) mergeEntriesLocked(entries []v2rayStatEntry) {
	for _, st := range entries {
		if st.Value <= 0 {
			continue
		}
		baseUser, isRes, dir, ok := parseManagedUserStat(st.Name)
		if !ok {
			continue
		}
		row, exists := tc.accum[baseUser]
		if !exists {
			row = &UserTrafficDelta{ProxyUser: baseUser}
			tc.accum[baseUser] = row
		}
		switch {
		case !isRes && dir == "uplink":
			row.StdUp += st.Value
		case !isRes && dir == "downlink":
			row.StdDown += st.Value
		case isRes && dir == "uplink":
			row.ResUp += st.Value
		case isRes && dir == "downlink":
			row.ResDown += st.Value
		}
	}
}

func (tc *TrafficCollector) NextBatch(runID string) *UserTrafficBatch {
	if tc == nil {
		return nil
	}
	tc.mu.Lock()
	defer tc.mu.Unlock()
	if tc.inFlight != nil {
		return tc.inFlight
	}
	if len(tc.accum) == 0 {
		return nil
	}
	entries := make([]UserTrafficDelta, 0, len(tc.accum))
	for _, row := range tc.accum {
		if row.StdUp > 0 || row.StdDown > 0 || row.ResUp > 0 || row.ResDown > 0 {
			entries = append(entries, *row)
		}
	}
	tc.accum = make(map[string]*UserTrafficDelta)
	if len(entries) == 0 {
		return nil
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ProxyUser < entries[j].ProxyUser })
	tc.batchSeq++
	prefix := strings.TrimSpace(runID)
	if prefix == "" {
		prefix = "agent"
	}
	tc.inFlight = &UserTrafficBatch{
		BatchID:    fmt.Sprintf("%s-%d", prefix, tc.batchSeq),
		CapturedAt: time.Now().UnixMilli(),
		Entries:    entries,
	}
	return tc.inFlight
}

func (tc *TrafficCollector) AckBatch(batchID string) {
	if tc == nil || strings.TrimSpace(batchID) == "" {
		return
	}
	tc.mu.Lock()
	if tc.inFlight != nil && tc.inFlight.BatchID == batchID {
		tc.inFlight = nil
	}
	tc.mu.Unlock()
}

func (tc *TrafficCollector) Start(ctx context.Context, interval time.Duration) {
	if tc == nil {
		return
	}
	if interval < 5*time.Second {
		interval = 15 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				_ = tc.PollNow(ctx)
			case <-ctx.Done():
				return
			}
		}
	}()
}
