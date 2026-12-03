package cli

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/wade6716/check-google-region/internal/config"
	"github.com/wade6716/check-google-region/internal/detector"
	"github.com/wade6716/check-google-region/internal/notifier"
	"github.com/wade6716/check-google-region/internal/storage"
)

type fakeDetector struct {
	v4     detector.StackResult
	v6     detector.StackResult
	verify bool
}

func (f *fakeDetector) DetectStack(family detector.IPFamily, _ bool) detector.StackResult {
	if family == detector.FamilyIPv6 {
		return f.v6
	}
	return f.v4
}

func (f *fakeDetector) VerifyChange(_ string, _ detector.IPFamily, _ time.Duration) bool {
	return f.verify
}

type fakeNotifier struct {
	stackAlerts   []notifier.StackAlertParams
	startupAlerts []notifier.StartupNotificationParams
	returnOK      bool
}

func (f *fakeNotifier) SendStackAlert(p notifier.StackAlertParams) bool {
	f.stackAlerts = append(f.stackAlerts, p)
	return f.returnOK
}

func (f *fakeNotifier) SendStartupNotification(p notifier.StartupNotificationParams) bool {
	f.startupAlerts = append(f.startupAlerts, p)
	return f.returnOK
}

func newTestStore(t *testing.T) (*storage.StateManager, config.Config) {
	t.Helper()
	stateFile := filepath.Join(t.TempDir(), "state.json")
	return storage.NewStateManager(stateFile), config.Config{StateFile: stateFile}
}

func TestParseFlags(t *testing.T) {
	opts, err := ParseArgs([]string{"--check"})
	if err != nil || !opts.Check || opts.TestEmail || opts.IPv4Only || opts.IPv6Only {
		t.Fatalf("unexpected opts: %+v err=%v", opts, err)
	}

	opts, err = ParseArgs([]string{"--ipv4-only"})
	if err != nil || !opts.IPv4Only {
		t.Fatalf("expected IPv4Only=true, got %+v err=%v", opts, err)
	}

	opts, err = ParseArgs([]string{"-6"})
	if err != nil || !opts.IPv6Only {
		t.Fatalf("expected IPv6Only=true, got %+v err=%v", opts, err)
	}

	opts, err = ParseArgs([]string{"--daemon", "--interval", "300"})
	if err != nil || !opts.Daemon || !opts.IntervalSet || opts.Interval != 300 {
		t.Fatalf("unexpected daemon opts: %+v err=%v", opts, err)
	}

	opts, err = ParseArgs([]string{"--proxy", "http://127.0.0.1:1080"})
	if err != nil || opts.Proxy != "http://127.0.0.1:1080" {
		t.Fatalf("unexpected proxy opts: %+v err=%v", opts, err)
	}
}

func TestStartupNotifiesEvenWithExistingUnchangedState(t *testing.T) {
	store, cfg := newTestStore(t)
	store.Save(&storage.RegionState{
		IPv4:     storage.StackState{Country: storage.StrPtr("US"), IP: storage.StrPtr("1.2.3.4"), UpdatedAt: storage.StrPtr("2026-12-03T08:00:00+08:00")},
		Hostname: storage.StrPtr("test-host"),
	})

	det := &fakeDetector{
		v4:     detector.StackResult{Family: detector.FamilyIPv4, Available: true, Country: "US", PublicIP: "1.2.3.4", Source: "YouTube Premium"},
		v6:     detector.StackResult{Family: detector.FamilyIPv6, Available: false},
		verify: true,
	}
	noti := &fakeNotifier{returnOK: true}

	RunCycle(cfg, store, det, noti, Options{}, true)

	if len(noti.startupAlerts) != 1 {
		t.Fatalf("expected 1 startup alert, got %d", len(noti.startupAlerts))
	}
	if len(noti.stackAlerts) != 0 {
		t.Fatalf("expected 0 stack alerts, got %d", len(noti.stackAlerts))
	}
	if got := storage.StrVal(store.Load().IPv4.Country); got != "US" {
		t.Fatalf("expected US persisted, got %q", got)
	}
}

func TestFirstRunWithoutStateFileSendsInitialNotification(t *testing.T) {
	store, cfg := newTestStore(t)
	det := &fakeDetector{
		v4:     detector.StackResult{Family: detector.FamilyIPv4, Available: true, Country: "US", PublicIP: "1.2.3.4", Source: "YouTube Premium"},
		v6:     detector.StackResult{Family: detector.FamilyIPv6, Available: false},
		verify: true,
	}
	noti := &fakeNotifier{returnOK: true}

	// Cycle 1: no state file -> initial notification
	RunCycle(cfg, store, det, noti, Options{}, false)
	if len(noti.startupAlerts) != 1 {
		t.Fatalf("expected 1 initial notification, got %d", len(noti.startupAlerts))
	}

	// Cycle 2: unchanged US -> silent
	noti.startupAlerts = nil
	noti.stackAlerts = nil
	RunCycle(cfg, store, det, noti, Options{}, false)
	if len(noti.startupAlerts) != 0 || len(noti.stackAlerts) != 0 {
		t.Fatalf("expected no alerts on unchanged cycle 2")
	}
}

func TestJitterUSToNoneThenRecoveryNotifiesBothTimes(t *testing.T) {
	store, cfg := newTestStore(t)
	store.Save(&storage.RegionState{
		IPv4:     storage.StackState{Country: storage.StrPtr("US"), IP: storage.StrPtr("1.2.3.4"), UpdatedAt: storage.StrPtr("2026-12-03T08:00:00+08:00")},
		Hostname: storage.StrPtr("test-host"),
	})

	v6Down := detector.StackResult{Family: detector.FamilyIPv6, Available: false}
	v4None := detector.StackResult{Family: detector.FamilyIPv4, Available: true, Country: "", PublicIP: "1.2.3.4", Source: "none"}
	v4US := detector.StackResult{Family: detector.FamilyIPv4, Available: true, Country: "US", PublicIP: "1.2.3.4", Source: "YouTube Premium"}

	// Cycle 1: US -> None (verified) -> notify failure & save null country
	noti1 := &fakeNotifier{returnOK: true}
	RunCycle(cfg, store, &fakeDetector{v4: v4None, v6: v6Down, verify: true}, noti1, Options{}, false)
	if len(noti1.stackAlerts) != 1 {
		t.Fatalf("expected 1 failure alert, got %d", len(noti1.stackAlerts))
	}
	if noti1.stackAlerts[0].OldCountry != "US" || noti1.stackAlerts[0].NewCountry != "" || noti1.stackAlerts[0].OldWasError {
		t.Fatalf("unexpected alert params: %+v", noti1.stackAlerts[0])
	}
	st1 := store.Load()
	if st1.IPv4.Country != nil || st1.IPv4.UpdatedAt == nil {
		t.Fatalf("expected country=nil and updated_at!=nil after failure, got %+v", st1.IPv4)
	}

	// Cycle 2: None -> None -> silent (no spam)
	noti2 := &fakeNotifier{returnOK: true}
	RunCycle(cfg, store, &fakeDetector{v4: v4None, v6: v6Down, verify: true}, noti2, Options{}, false)
	if len(noti2.stackAlerts) != 0 {
		t.Fatalf("expected 0 alerts on repeated None, got %d", len(noti2.stackAlerts))
	}

	// Cycle 3: None -> US -> MUST send recovery notification!
	noti3 := &fakeNotifier{returnOK: true}
	RunCycle(cfg, store, &fakeDetector{v4: v4US, v6: v6Down, verify: true}, noti3, Options{}, false)
	if len(noti3.stackAlerts) != 1 {
		t.Fatalf("expected 1 recovery alert, got %d", len(noti3.stackAlerts))
	}
	if noti3.stackAlerts[0].OldCountry != "" || noti3.stackAlerts[0].NewCountry != "US" || !noti3.stackAlerts[0].OldWasError {
		t.Fatalf("unexpected recovery alert params: %+v", noti3.stackAlerts[0])
	}
	if got := storage.StrVal(store.Load().IPv4.Country); got != "US" {
		t.Fatalf("expected US saved after recovery, got %q", got)
	}

	// Cycle 4: US -> US -> silent
	noti4 := &fakeNotifier{returnOK: true}
	RunCycle(cfg, store, &fakeDetector{v4: v4US, v6: v6Down, verify: true}, noti4, Options{}, false)
	if len(noti4.stackAlerts) != 0 {
		t.Fatalf("expected 0 alerts on stable US, got %d", len(noti4.stackAlerts))
	}
}

func TestStartupFailureThenNextCycleRecoveryNotifies(t *testing.T) {
	store, cfg := newTestStore(t)
	v6Down := detector.StackResult{Family: detector.FamilyIPv6, Available: false}
	v4None := detector.StackResult{Family: detector.FamilyIPv4, Available: true, Country: "", PublicIP: "1.2.3.4", Source: "none"}
	v4JP := detector.StackResult{Family: detector.FamilyIPv4, Available: true, Country: "JP", PublicIP: "1.2.3.4", Source: "YouTube Premium"}

	// Startup detects None
	noti1 := &fakeNotifier{returnOK: true}
	RunCycle(cfg, store, &fakeDetector{v4: v4None, v6: v6Down, verify: true}, noti1, Options{}, true)
	if len(noti1.startupAlerts) != 1 {
		t.Fatalf("expected 1 startup alert, got %d", len(noti1.startupAlerts))
	}
	if store.Load().IPv4.Country != nil {
		t.Fatal("expected nil country after failed startup detection")
	}

	// Next cycle detects JP -> must notify!
	noti2 := &fakeNotifier{returnOK: true}
	RunCycle(cfg, store, &fakeDetector{v4: v4JP, v6: v6Down, verify: true}, noti2, Options{}, false)
	if len(noti2.stackAlerts) != 1 {
		t.Fatalf("expected 1 recovery alert, got %d", len(noti2.stackAlerts))
	}
	if noti2.stackAlerts[0].NewCountry != "JP" || !noti2.stackAlerts[0].OldWasError {
		t.Fatalf("unexpected recovery alert: %+v", noti2.stackAlerts[0])
	}
	if got := storage.StrVal(store.Load().IPv4.Country); got != "JP" {
		t.Fatalf("expected JP saved, got %q", got)
	}
}

func TestFlappingVerifyFailurePreservesPreviousState(t *testing.T) {
	store, cfg := newTestStore(t)
	store.Save(&storage.RegionState{
		IPv4:     storage.StackState{Country: storage.StrPtr("US"), IP: storage.StrPtr("1.2.3.4"), UpdatedAt: storage.StrPtr("2026-12-03T08:00:00+08:00")},
		Hostname: storage.StrPtr("test-host"),
	})

	det := &fakeDetector{
		v4:     detector.StackResult{Family: detector.FamilyIPv4, Available: true, Country: "", PublicIP: "1.2.3.4", Source: "none"},
		v6:     detector.StackResult{Family: detector.FamilyIPv6, Available: false},
		verify: false,
	}
	noti := &fakeNotifier{returnOK: true}

	RunCycle(cfg, store, det, noti, Options{}, false)
	if len(noti.stackAlerts) != 0 {
		t.Fatalf("expected no alert when verify fails, got %d", len(noti.stackAlerts))
	}
	if got := storage.StrVal(store.Load().IPv4.Country); got != "US" {
		t.Fatalf("expected US preserved on flapping, got %q", got)
	}
}

func TestDeliveryFailurePreservesPreviousStateForRetry(t *testing.T) {
	store, cfg := newTestStore(t)
	store.Save(&storage.RegionState{
		IPv4:     storage.StackState{Country: nil, IP: storage.StrPtr("1.2.3.4"), UpdatedAt: storage.StrPtr("2026-12-03T08:00:00+08:00")},
		Hostname: storage.StrPtr("test-host"),
	})

	det := &fakeDetector{
		v4:     detector.StackResult{Family: detector.FamilyIPv4, Available: true, Country: "US", PublicIP: "1.2.3.4", Source: "YouTube Premium"},
		v6:     detector.StackResult{Family: detector.FamilyIPv6, Available: false},
		verify: true,
	}
	noti := &fakeNotifier{returnOK: false}

	RunCycle(cfg, store, det, noti, Options{}, false)
	if len(noti.stackAlerts) != 1 {
		t.Fatalf("expected 1 alert attempt, got %d", len(noti.stackAlerts))
	}
	if store.Load().IPv4.Country != nil {
		t.Fatal("expected nil country preserved when delivery fails")
	}
}

func TestRunDaemonSetsIsStartupOnlyOnFirstCycle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var calls []bool
	exitCode := RunDaemon(ctx, 1, func(isStartup bool) {
		calls = append(calls, isStartup)
		if len(calls) >= 2 {
			cancel()
		}
	})

	if exitCode != 0 {
		t.Fatalf("expected exit code 0, got %d", exitCode)
	}
	if len(calls) != 2 || !calls[0] || calls[1] {
		t.Fatalf("expected [true, false], got %v", calls)
	}
}
