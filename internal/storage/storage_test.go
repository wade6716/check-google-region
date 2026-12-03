package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAndLoadDualStackJSON(t *testing.T) {
	dir := t.TempDir()
	stateFile := filepath.Join(dir, "test_state.json")
	mgr := NewStateManager(stateFile)

	state := &RegionState{
		IPv4: StackState{
			Country:   StrPtr("US"),
			IP:        StrPtr("1.2.3.4"),
			UpdatedAt: StrPtr("2026-09-30T10:00:00Z"),
		},
		IPv6: StackState{
			Country:   StrPtr("HK"),
			IP:        StrPtr("2400::1"),
			UpdatedAt: StrPtr("2026-09-30T10:00:00Z"),
		},
		Hostname: StrPtr("test-host"),
	}

	if !mgr.Save(state) {
		t.Fatal("expected Save to return true")
	}
	if _, err := os.Stat(stateFile); err != nil {
		t.Fatalf("state file missing: %v", err)
	}

	loaded := mgr.Load()
	if loaded == nil {
		t.Fatal("expected non-nil loaded state")
	}
	if StrVal(loaded.IPv4.Country) != "US" || StrVal(loaded.IPv4.IP) != "1.2.3.4" {
		t.Fatalf("unexpected IPv4 state: %+v", loaded.IPv4)
	}
	if StrVal(loaded.IPv6.Country) != "HK" || StrVal(loaded.IPv6.IP) != "2400::1" {
		t.Fatalf("unexpected IPv6 state: %+v", loaded.IPv6)
	}
	if loaded.Country() != "US" {
		t.Fatalf("expected compatibility Country() == US, got %q", loaded.Country())
	}
	if StrVal(loaded.Hostname) != "test-host" {
		t.Fatalf("expected hostname test-host, got %q", StrVal(loaded.Hostname))
	}
}

func TestLoadLegacySingleStackJSON(t *testing.T) {
	dir := t.TempDir()
	stateFile := filepath.Join(dir, "test_state.json")
	oldJSON := `{"country": "JP", "ip": "5.6.7.8", "updated_at": "2026-09-30", "hostname": "old-host"}`
	if err := os.WriteFile(stateFile, []byte(oldJSON), 0o644); err != nil {
		t.Fatalf("failed to write legacy json: %v", err)
	}

	mgr := NewStateManager(stateFile)
	loaded := mgr.Load()
	if loaded == nil {
		t.Fatal("expected non-nil loaded state")
	}
	if StrVal(loaded.IPv4.Country) != "JP" || StrVal(loaded.IPv4.IP) != "5.6.7.8" {
		t.Fatalf("unexpected migrated IPv4 state: %+v", loaded.IPv4)
	}
	if loaded.IPv6.Country != nil {
		t.Fatalf("expected nil IPv6 country, got %v", *loaded.IPv6.Country)
	}
}

func TestLoadLegacyTxtMigration(t *testing.T) {
	dir := t.TempDir()
	stateFile := filepath.Join(dir, "test_state.json")
	legacyTxt := filepath.Join(dir, "test_state.txt")
	if err := os.WriteFile(legacyTxt, []byte("SG\n"), 0o644); err != nil {
		t.Fatalf("failed to write legacy txt: %v", err)
	}

	mgr := NewStateManager(stateFile)
	loaded := mgr.Load()
	if loaded == nil {
		t.Fatal("expected non-nil loaded state from legacy txt")
	}
	if loaded.Country() != "SG" || StrVal(loaded.IPv4.Country) != "SG" {
		t.Fatalf("expected SG, got %q", loaded.Country())
	}
	if loaded.IPv6.Country != nil {
		t.Fatalf("expected nil IPv6 country, got %v", *loaded.IPv6.Country)
	}
}
