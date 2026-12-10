package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// sing-box overrides StatsService_ServiceDesc.ServiceName in experimental/v2rayapi/stats.go:init()
// to "v2ray.core.app.stats.command.StatsService" for V2Ray compatibility.
const (
	v2rayQueryStatsPath        = "/v2ray.core.app.stats.command.StatsService/QueryStats"
	maxV2RayStatsResponseBytes = 4 << 20
)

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

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("v2ray_api HTTP %d", resp.StatusCode)
	}
	contentType := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if !strings.HasPrefix(contentType, "application/grpc") {
		return nil, fmt.Errorf("v2ray_api unexpected content-type %q", resp.Header.Get("Content-Type"))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxV2RayStatsResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxV2RayStatsResponseBytes {
		return nil, fmt.Errorf("v2ray_api response exceeded %d byte limit", maxV2RayStatsResponseBytes)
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

func satAddInt64(a, b int64) int64 {
	if a < 0 {
		a = 0
	}
	if b < 0 {
		b = 0
	}
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

type persistedTrafficState struct {
	BatchSeq uint64             `json:"batchSeq,omitempty"`
	InFlight *UserTrafficBatch  `json:"inFlight,omitempty"`
	Accum    []UserTrafficDelta `json:"accum,omitempty"`
}

func resolveTrafficStatePath(explicit string) string {
	explicit = strings.TrimSpace(explicit)
	if explicit != "" {
		return filepath.Clean(explicit)
	}
	const defaultDir = "/var/lib/pulse-vps-agent"
	if os.MkdirAll(defaultDir, 0o700) == nil {
		if probe, err := os.CreateTemp(defaultDir, ".probe-*"); err == nil {
			probeName := probe.Name()
			_ = probe.Close()
			_ = os.Remove(probeName)
			return filepath.Join(defaultDir, "traffic-state.json")
		}
	}
	return filepath.Join(os.TempDir(), "pulse-vps-agent-traffic-state.json")
}

func writeFile0600Atomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// TrafficCollector polls sing-box v2ray_api stats with reset=true and buffers
// per-user byte deltas with retry-safe batch IDs for delivery to the Prism server.
type TrafficCollector struct {
	client *http.Client

	mu                sync.Mutex
	addr              string
	statePath         string
	hasPersistedState bool
	accum             map[string]*UserTrafficDelta
	inFlight          *UserTrafficBatch
	batchSeq          uint64
	lastErr           string
}

func NewTrafficCollector() *TrafficCollector {
	return &TrafficCollector{
		client: newH2CClient(4 * time.Second),
		accum:  make(map[string]*UserTrafficDelta),
	}
}

func (tc *TrafficCollector) SetStatePath(path string) {
	if tc == nil {
		return
	}
	tc.mu.Lock()
	tc.statePath = strings.TrimSpace(path)
	tc.mu.Unlock()
}

func (tc *TrafficCollector) HasPending() bool {
	if tc == nil {
		return false
	}
	tc.mu.Lock()
	defer tc.mu.Unlock()
	if tc.inFlight != nil && len(tc.inFlight.Entries) > 0 {
		return true
	}
	for _, row := range tc.accum {
		if row.StdUp > 0 || row.StdDown > 0 || row.ResUp > 0 || row.ResDown > 0 {
			return true
		}
	}
	return false
}

func (tc *TrafficCollector) mergeDeltaLocked(d UserTrafficDelta) {
	pu := strings.TrimSpace(d.ProxyUser)
	if pu == "" {
		return
	}
	su := maxInt64(0, d.StdUp)
	sd := maxInt64(0, d.StdDown)
	ru := maxInt64(0, d.ResUp)
	rd := maxInt64(0, d.ResDown)
	if su == 0 && sd == 0 && ru == 0 && rd == 0 {
		return
	}
	row, exists := tc.accum[pu]
	if !exists {
		row = &UserTrafficDelta{ProxyUser: pu}
		tc.accum[pu] = row
	}
	row.StdUp = satAddInt64(row.StdUp, su)
	row.StdDown = satAddInt64(row.StdDown, sd)
	row.ResUp = satAddInt64(row.ResUp, ru)
	row.ResDown = satAddInt64(row.ResDown, rd)
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// LoadState reloads any unacked in-flight batch (preserving BatchID for idempotent retry)
// and buffered deltas persisted during a prior graceful shutdown.
func (tc *TrafficCollector) LoadState() error {
	if tc == nil {
		return nil
	}
	tc.mu.Lock()
	defer tc.mu.Unlock()
	if tc.statePath == "" {
		return nil
	}
	raw, err := os.ReadFile(tc.statePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var st persistedTrafficState
	if err := json.Unmarshal(raw, &st); err != nil {
		return fmt.Errorf("parse traffic state %s failed: %w", tc.statePath, err)
	}
	if st.BatchSeq > tc.batchSeq {
		tc.batchSeq = st.BatchSeq
	}
	if st.InFlight != nil && strings.TrimSpace(st.InFlight.BatchID) != "" && len(st.InFlight.Entries) > 0 {
		cleanEntries := make([]UserTrafficDelta, 0, len(st.InFlight.Entries))
		for _, e := range st.InFlight.Entries {
			e.ProxyUser = strings.TrimSpace(e.ProxyUser)
			e.StdUp = maxInt64(0, e.StdUp)
			e.StdDown = maxInt64(0, e.StdDown)
			e.ResUp = maxInt64(0, e.ResUp)
			e.ResDown = maxInt64(0, e.ResDown)
			if e.ProxyUser != "" && (e.StdUp > 0 || e.StdDown > 0 || e.ResUp > 0 || e.ResDown > 0) {
				cleanEntries = append(cleanEntries, e)
			}
		}
		if len(cleanEntries) > 0 {
			if tc.inFlight == nil {
				tc.inFlight = &UserTrafficBatch{
					BatchID:    strings.TrimSpace(st.InFlight.BatchID),
					CapturedAt: st.InFlight.CapturedAt,
					Entries:    cleanEntries,
				}
			} else {
				for _, e := range cleanEntries {
					tc.mergeDeltaLocked(e)
				}
			}
		}
	}
	for _, d := range st.Accum {
		tc.mergeDeltaLocked(d)
	}
	tc.hasPersistedState = true
	return nil
}

func (tc *TrafficCollector) persistLocked() error {
	if tc.statePath == "" {
		return nil
	}
	accumList := make([]UserTrafficDelta, 0, len(tc.accum))
	for _, row := range tc.accum {
		if row.StdUp > 0 || row.StdDown > 0 || row.ResUp > 0 || row.ResDown > 0 {
			accumList = append(accumList, *row)
		}
	}
	if tc.inFlight == nil && len(accumList) == 0 {
		if err := os.Remove(tc.statePath); err != nil && !os.IsNotExist(err) {
			return err
		}
		tc.hasPersistedState = false
		return nil
	}
	sort.Slice(accumList, func(i, j int) bool { return accumList[i].ProxyUser < accumList[j].ProxyUser })
	st := persistedTrafficState{
		BatchSeq: tc.batchSeq,
		InFlight: tc.inFlight,
		Accum:    accumList,
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := writeFile0600Atomic(tc.statePath, raw); err != nil {
		return err
	}
	tc.hasPersistedState = true
	return nil
}

// SaveState persists any unacked in-flight batch and buffered deltas to a mode-0600 file
// (or removes the file if all traffic has been acknowledged).
func (tc *TrafficCollector) SaveState() error {
	if tc == nil {
		return nil
	}
	tc.mu.Lock()
	defer tc.mu.Unlock()
	return tc.persistLocked()
}

// flushTrafficOnShutdown performs a bounded 3-second final poll & report flush on SIGTERM,
// persisting any unacknowledged in-flight batch and buffered deltas to disk so upgrades or
// restarts never lose collected bytes.
func flushTrafficOnShutdown(tc *TrafficCollector, push func(context.Context) error) error {
	if tc == nil {
		return nil
	}
	flushCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	pollCtx, pollCancel := context.WithTimeout(flushCtx, time.Second)
	_ = tc.PollNow(pollCtx)
	pollCancel()
	if push != nil {
		for i := 0; i < 2 && tc.HasPending() && flushCtx.Err() == nil; i++ {
			if err := push(flushCtx); err != nil {
				log.Printf("shutdown traffic flush failed: %v", err)
				break
			}
		}
	}
	return tc.SaveState()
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
			row.StdUp = satAddInt64(row.StdUp, st.Value)
		case !isRes && dir == "downlink":
			row.StdDown = satAddInt64(row.StdDown, st.Value)
		case isRes && dir == "uplink":
			row.ResUp = satAddInt64(row.ResUp, st.Value)
		case isRes && dir == "downlink":
			row.ResDown = satAddInt64(row.ResDown, st.Value)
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
	if tc.hasPersistedState {
		_ = tc.persistLocked()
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
		if tc.hasPersistedState {
			_ = tc.persistLocked()
		}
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
