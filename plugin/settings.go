package plugin

import (
	"strconv"
	"strings"
	"time"
)

// Setting keys use dots (terminal1.host). The host takes a setting key as an
// opaque string everywhere (settings_get, the plugin_settings table, the
// tcp:@setting permission, which splits only on ':'), so a dot is fine; it is
// the form the setting-bound grant in manifest.json names.
const (
	slots           = 2
	defaultPort     = 20007
	defaultPassword = "000000" // UNVERIFIED: used when the password setting is empty
)

func slotKey(slot int) string { return "terminal" + strconv.Itoa(slot) } // slot is 1 or 2

// terminal is one configured card terminal (a fixed setting pair).
type terminal struct {
	Slot   int
	Host   string
	Port   int
	Label  string
	portOK bool
}

func (t terminal) ReaderID() string { return slotKey(t.Slot) }
func (t terminal) Configured() bool { return t.Host != "" }
func (t terminal) Addr() string     { return t.Host + ":" + strconv.Itoa(t.Port) }

func (t terminal) Valid() bool {
	return t.Configured() && t.portOK && validateAddress(t.Host, t.Port) == nil
}

func (h Host) setting(key string) string {
	if h.Setting == nil {
		return ""
	}
	return h.Setting(key)
}

func (h Host) terminalAt(slot int) terminal {
	k := slotKey(slot)
	t := terminal{Slot: slot, Host: h.setting(k + ".host"), Label: strings.TrimSpace(h.setting(k + ".label"))}
	// Host and the value are used exactly as saved: a padded value is invalid,
	// never silently trimmed into a different address than the grant names.
	t.Port, t.portOK = parsePort(h.setting(k + ".port"))
	return t
}

func (h Host) terminals() [slots]terminal {
	var out [slots]terminal
	for i := range out {
		out[i] = h.terminalAt(i + 1)
	}
	return out
}

// terminalByReader resolves a reader id (terminal1 / terminal2).
func (h Host) terminalByReader(id string) (terminal, bool) {
	for i := 1; i <= slots; i++ {
		if id == slotKey(i) {
			return h.terminalAt(i), true
		}
	}
	return terminal{}, false
}

// duplicateOf reports that terminal 2 repeats terminal 1's address: it is then
// needs_setup, and never used.
func (h Host) duplicateOf(t terminal) bool {
	if t.Slot != 2 {
		return false
	}
	o := h.terminalAt(1)
	return o.Configured() && o.Host == t.Host && o.Port == t.Port
}

// password returns the ECR password. Empty setting = defaultPassword
// (UNVERIFIED). ok is false when it is not six digits.
func (h Host) password() (string, bool) {
	p := strings.TrimSpace(h.setting("password"))
	if p == "" {
		p = defaultPassword
	}
	if len(p) != 6 {
		return "", false
	}
	for i := 0; i < 6; i++ {
		if p[i] < '0' || p[i] > '9' {
			return "", false
		}
	}
	return p, true
}

// t3 is the wait for a terminal's acknowledgement (setting t3_seconds, 2..20,
// default 5).
func (h Host) t3() time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(h.setting("t3_seconds")))
	if err != nil || n < 2 || n > 20 {
		return 5 * time.Second
	}
	return time.Duration(n) * time.Second
}

func (h Host) requireRegistration() bool {
	return isOn(h.setting("require_registration"))
}

// printOnTill: the terminal hands its receipts to the till instead of printing
// them (setting print_on_till, off by default).
func (h Host) printOnTill() bool { return isOn(h.setting("print_on_till")) }

// settleByLast: a payment whose end was lost may be decided from the terminal's
// last transaction (06 20). No setting reaches it: whether a real terminal shows
// its automatic reversal there, and how long it waits for our acknowledgement
// (T3 is only a default, PA00P016 5.2.5), is not verified
// (docs/real-terminal-test-plan.md, test 1). Only tests set Host.SettleByLast.
func (h Host) settleByLast() bool { return h.SettleByLast }

func isOn(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "on", "yes":
		return true
	}
	return false
}

// ISO 4217 numeric codes for the currency choices the manifest offers (the
// same list as the SumUp plugin).
var currencyNumeric = map[string]uint16{
	"aud": 36, "brl": 986, "cad": 124, "chf": 756, "czk": 203, "dkk": 208, "eur": 978, "gbp": 826,
	"mxn": 484, "nok": 578, "pen": 604, "pln": 985, "ron": 946, "sek": 752, "usd": 840,
}

// resolveCurrency returns the numeric code to send and a decline slug. The
// saved choice "auto" (default) follows the sale's currency; a manual choice
// must equal it, otherwise the payment is declined rather than charged in the
// wrong currency. An auto setting with no sale currency sends none (the
// terminal's own).
func resolveCurrency(saved, sale string) (uint16, string) {
	saved = strings.ToLower(strings.TrimSpace(saved))
	sale = strings.ToLower(strings.TrimSpace(sale))
	if saved == "" {
		saved = "auto"
	}
	if saved != "auto" {
		if _, ok := currencyNumeric[saved]; !ok {
			return 0, declineCurrencyUnsupported
		}
		if sale != "" && sale != saved {
			return 0, declineCurrencyMismatch
		}
		sale = saved
	}
	if sale == "" {
		return 0, ""
	}
	n, ok := currencyNumeric[sale]
	if !ok {
		return 0, declineCurrencyUnsupported
	}
	return n, ""
}
