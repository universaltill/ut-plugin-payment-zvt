package plugin

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// German is complete (the guard only notes a missing key) and keeps the words of
// the German word list that matter at the card machine.
func TestGermanTexts(t *testing.T) {
	read := func(p string) map[string]string {
		raw, err := os.ReadFile("../" + p)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	en, de := read("locales/en.json"), read("locales/de.json")
	for k := range en {
		if strings.TrimSpace(de[k]) == "" {
			t.Errorf("%s has no German text", k)
		}
	}
	for k, v := range de {
		for _, bad := range []string{"Rückerstattung", "Kartengerät", "Quittung", "Laden ", "Führungskraft", "Zahlungsmethode", "...", "\"", " du ", " dein"} {
			if strings.Contains(v, bad) {
				t.Errorf("%s: %q must not be used: %q", k, bad, v)
			}
		}
	}
	// "cancel": abbrechen while a payment runs, stornieren for one that is paid.
	if de["payment_zvt.action.cancel"] != "Abbrechen" || !strings.Contains(de["payment_zvt.err.void_not_possible"], "stornieren") {
		t.Error("cancel wording")
	}
	raw, err := os.ReadFile("../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct{ Locales []string }
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if strings.Join(m.Locales, " ") != "en-US de-DE" {
		t.Errorf("locales %v", m.Locales)
	}
}
