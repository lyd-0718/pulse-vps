package main

import (
	"encoding/json"
	"testing"
)

func TestQuickLinksDefaultAndRedaction(t *testing.T) {
	store := newTestStore(t)

	// Unauthenticated view must not leak private quick links (e.g. /admin URLs).
	pub, err := store.ReadSettings(false)
	if err != nil {
		t.Fatalf("read public settings: %v", err)
	}
	if len(pub.QuickLinks) != 0 {
		t.Fatalf("expected quick links hidden when unauthenticated, got %+v", pub.QuickLinks)
	}

	// Authenticated view seeds the default 聚合订阅 link.
	priv, err := store.ReadSettings(true)
	if err != nil {
		t.Fatalf("read admin settings: %v", err)
	}
	if len(priv.QuickLinks) != 1 || priv.QuickLinks[0].Name != "聚合订阅" || priv.QuickLinks[0].URL != "https://sub.ydiws.xyz/admin" {
		t.Fatalf("unexpected default quick links: %+v", priv.QuickLinks)
	}

	// Updating quick links persists valid HTTP(S) links and filters unsafe schemes.
	raw, _ := json.Marshal([]QuickLink{
		{Name: "聚合订阅", URL: "https://sub.ydiws.xyz/admin"},
		{Name: "Bad", URL: "javascript:alert(1)"},
	})
	if err := store.UpdateSettings(map[string]string{"quick_links_json": string(raw)}); err != nil {
		t.Fatalf("update settings: %v", err)
	}
	reloaded, err := store.ReadSettings(true)
	if err != nil {
		t.Fatalf("reload settings: %v", err)
	}
	if len(reloaded.QuickLinks) != 1 || reloaded.QuickLinks[0].URL != "https://sub.ydiws.xyz/admin" {
		t.Fatalf("expected unsafe link filtered out, got %+v", reloaded.QuickLinks)
	}
}
