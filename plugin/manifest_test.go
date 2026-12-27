package plugin

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type manifestFile struct {
	Permissions []string `json:"permissions"`
	Entries     []struct {
		Type         string `json:"type"`
		Key          string `json:"key"`
		Label        string `json:"label"`
		TriggerEvent string `json:"trigger_event"`
		Config       struct {
			Wait int `json:"authorize_wait_seconds"`
		} `json:"config"`
	} `json:"entries"`
	Hooks []struct{ Event, Action string } `json:"hooks"`
	Set   []struct {
		Key     string                          `json:"key"`
		Type    string                          `json:"type"`
		Scope   string                          `json:"scope"`
		Label   string                          `json:"label"`
		Help    string                          `json:"help"`
		Options []struct{ Value, Label string } `json:"options"`
	} `json:"settings"`
	MinPOS string `json:"min_pos_version"`
}

func loadManifest(t *testing.T) manifestFile {
	t.Helper()
	raw, err := os.ReadFile("../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m manifestFile
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func loadLocale(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile("../locales/en.json")
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// Every setting label, help and option key resolves in en.json (the guard
// script checks translations; this pins English).
func TestSettingsLabelsResolve(t *testing.T) {
	m, en := loadManifest(t), loadLocale(t)
	for _, s := range m.Set {
		for _, k := range []string{s.Label, s.Help} {
			if !strings.HasPrefix(k, "payment_zvt.") || en[k] == "" {
				t.Errorf("setting %s: key %q missing from locales/en.json", s.Key, k)
			}
		}
		for _, o := range s.Options {
			if en[o.Label] == "" {
				t.Errorf("setting %s option %s: key %q missing", s.Key, o.Value, o.Label)
			}
		}
		if s.Scope != "register" {
			t.Errorf("setting %s scope %q, want register (per till, manager-only)", s.Key, s.Scope)
		}
	}
	for k := range en {
		if !strings.HasPrefix(k, "payment_zvt.") {
			t.Errorf("locale key %q lacks the payment_zvt. prefix", k)
		}
	}
}

// The code reads exactly these settings; each must be declared, and the two
// tcp:@setting grants must name declared keys and nothing wider.
func TestManifestMatchesCode(t *testing.T) {
	m := loadManifest(t)
	declared := map[string]string{}
	for _, s := range m.Set {
		declared[s.Key] = s.Type
	}
	for _, k := range []string{"terminal1.host", "terminal1.port", "terminal1.label", "terminal2.host", "terminal2.port",
		"terminal2.label", "password", "t3_seconds", "currency", "require_registration", "print_on_till"} {
		if declared[k] == "" {
			t.Errorf("setting %q read by the plugin is not declared", k)
		}
	}
	if declared["password"] != "secret" {
		t.Error("password must be a secret setting")
	}
	want := map[string]bool{"events:receive": true, "pos.tender": true, "storage": true,
		"tcp:@setting:terminal1.host:terminal1.port": true, "tcp:@setting:terminal2.host:terminal2.port": true}
	if len(m.Permissions) != len(want) {
		t.Errorf("permissions %v", m.Permissions)
	}
	for _, p := range m.Permissions {
		if !want[p] {
			t.Errorf("unexpected permission %q (never tcp:*, net:* or http:lan)", p)
		}
	}
	hooks := map[string]bool{}
	for _, h := range m.Hooks {
		hooks[h.Event] = true
	}
	for _, e := range []string{"payment.zvt.authorize", "payment.zvt.requested", "payment.zvt.refund", "payment.zvt.readers", "payment.zvt.status", "payment.zvt.cancel"} {
		if !hooks[e] {
			t.Errorf("hook %s missing", e)
		}
	}
	if hooks["payment.zvt.eod"] {
		t.Error("core has no end-of-day hook yet: declare .eod when its contract is agreed (ut-docs#1011)")
	}
	if len(m.Entries) != 1 || m.Entries[0].Key != "zvt" || m.Entries[0].TriggerEvent != "payment.zvt.requested" {
		t.Errorf("entries %+v", m.Entries)
	}
	if w := m.Entries[0].Config.Wait; w <= int(longWait.Seconds()) || w > maxWait {
		t.Errorf("authorize_wait_seconds %d", w)
	}
}

// Every decline slug the plugin can emit has a cashier string, and terminal
// text never reaches a state string.
func TestEveryDeclineSlugHasALocaleKey(t *testing.T) {
	en := loadLocale(t)
	for slug, key := range slugKeys {
		if en[key] == "" {
			t.Errorf("decline_code %q: locale key %q missing from en.json", slug, key)
		}
	}
	const outcomeUnknownKey = "payment_zvt.pay.unknown_title"
	if en[outcomeUnknownKey] == "" {
		t.Errorf("%s missing", outcomeUnknownKey)
	}
}

// The slug table and the emitted constants agree: a constant added without a
// locale mapping fails here.
func TestSlugTableIsComplete(t *testing.T) {
	emitted := []string{declineOutcomeUnknown, declineRefundDenied, declineRefundPartial, declineRefundNotSent, declineRefundStorage,
		declineVoidNotPossible, declineAlreadyRefunded,
		declineStorage, declineNoTime, declineTimeout, declineCancelledByTill, declineFailed, declinePrinter, declineInvalidReader,
		declineNotConfigured, declineInvalidAmount, declineInvalidPassword, declineCurrencyMismatch, declineCurrencyUnsupported,
		declineUnknownOriginal, declineInvalidRefund, declineUnreachable, declineNoReply, declineNotPermitted, declineRegistration,
		declineTerminalBusy, declineCancelled, declineGeneric}
	if len(emitted) != len(slugKeys) {
		t.Fatalf("%d slugs, %d in slugKeys", len(emitted), len(slugKeys))
	}
	for _, s := range emitted {
		if slugKeys[s] == "" {
			t.Errorf("slug %q has no locale key", s)
		}
	}
}

// The card wait of up to 285 s comes with till 0.45.1; v0.45.0 cuts at 30 s.
func TestNeedsTheTillThatGivesTheCardWait(t *testing.T) {
	if m := loadManifest(t); m.MinPOS != "0.45.1" {
		t.Fatalf("min_pos_version %q", m.MinPOS)
	}
}

// A void after a cancellation typed in on the terminal can pay the customer
// twice (terminal answers B5 instead of B4), so the till must not be told to send
// one yet (ut-docs#8965). Remove this test only together with that fix and after
// row 8 of docs/real-terminal-test-plan.md.
func TestManifestDoesNotOfferSameDayVoid(t *testing.T) {
	raw, err := os.ReadFile("../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "same_day_void") {
		t.Fatal("manifest.json declares same_day_void")
	}
}
