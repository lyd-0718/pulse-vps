package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallSingBoxStatsRouteSyntaxAndParity(t *testing.T) {
	srv, handler, _ := newTestServerWithMocks(t, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/install-singbox.sh", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /install-singbox.sh status=%d body=%s", rec.Code, rec.Body.String())
	}
	ct := rec.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "text/x-shellscript") {
		t.Fatalf("expected Content-Type text/x-shellscript, got %q", ct)
	}
	body := rec.Body.String()
	for _, needle := range []string{
		"#!/usr/bin/env bash",
		"set -euo pipefail",
		defaultSingBoxStatsDownloadBase,
		"with_v2ray_api",
		"SHA256SUMS",
		".pre-stats.bak",
		"rollback_binary",
		"sing-box@anytls",
		"hk-anytls",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("rendered /install-singbox.sh missing %q", needle)
		}
	}
	if strings.Contains(body, "/releases/latest/") {
		t.Fatalf("/install-singbox.sh must use dedicated singbox-stats release tag, never /releases/latest/")
	}

	// Verify byte-for-byte parity with scripts/install-singbox-stats.sh
	scriptDiskPath := filepath.Join("..", "scripts", "install-singbox-stats.sh")
	diskBytes, err := os.ReadFile(scriptDiskPath)
	if err != nil {
		t.Fatalf("read %s: %v", scriptDiskPath, err)
	}
	if string(diskBytes) != body {
		t.Fatalf("GET /install-singbox.sh drifted from scripts/install-singbox-stats.sh")
	}

	// Verify bash -n syntax check passes on rendered script
	tmpScript := filepath.Join(t.TempDir(), "install-singbox.sh")
	if err := os.WriteFile(tmpScript, []byte(body), 0o700); err != nil {
		t.Fatalf("write tmp script: %v", err)
	}
	if out, err := exec.Command("bash", "-n", tmpScript).CombinedOutput(); err != nil {
		t.Fatalf("bash -n failed on /install-singbox.sh: %v\n%s", err, string(out))
	}

	// Verify custom download base works and unsafe characters fall back to default
	srv.singBoxDownloadBase = "https://mirror.example.com/singbox-stats/"
	reqCustom := httptest.NewRequest(http.MethodGet, "/install-singbox.sh", nil)
	recCustom := httptest.NewRecorder()
	handler.ServeHTTP(recCustom, reqCustom)
	if !strings.Contains(recCustom.Body.String(), "https://mirror.example.com/singbox-stats") {
		t.Fatalf("expected custom download base to be rendered")
	}

	srv.singBoxDownloadBase = "https://bad.example.com/$(rm -rf /)"
	reqBad := httptest.NewRequest(http.MethodGet, "/install-singbox.sh", nil)
	recBad := httptest.NewRecorder()
	handler.ServeHTTP(recBad, reqBad)
	if !strings.Contains(recBad.Body.String(), defaultSingBoxStatsDownloadBase) {
		t.Fatalf("unsafe download base must fall back to default")
	}
}
