package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Freitext erscheint erst auf den Folien, wenn so viele Personen geantwortet haben,
// damit niemand an seinen Worten erkennbar ist (Vorgabe des Designsystems).
const minFreitext = 5

const maxText = 600

// Frage ist ein Eintrag eines Fragebogens. Typen: skala, auswahl, mehrfach, text, abschnitt.
type Frage struct {
	ID        string   `json:"id,omitempty"`
	Typ       string   `json:"typ"`
	Frage     string   `json:"frage,omitempty"`
	Titel     string   `json:"titel,omitempty"` // nur bei abschnitt
	Text      string   `json:"text,omitempty"`  // nur bei abschnitt
	Optionen  []string `json:"optionen,omitempty"`
	Von       int      `json:"von,omitempty"`
	Bis       int      `json:"bis,omitempty"`
	Umgekehrt bool     `json:"umgekehrt,omitempty"` // kleiner = besser (z. B. Noten)
	Links     string   `json:"links,omitempty"`
	Rechts    string   `json:"rechts,omitempty"`
}

func (f Frage) von() int {
	if f.Von == 0 && f.Bis == 0 {
		return 1
	}
	return f.Von
}

func (f Frage) bis() int {
	if f.Bis == 0 {
		return 5
	}
	return f.Bis
}

// Fragebogen ist eine JSON-Datei in fragen/ oder im Ordner „Fragen“ im Datenordner.
type Fragebogen struct {
	ID         string  `json:"-"`
	Name       string  `json:"name"`
	Titel      string  `json:"titel"`
	Untertitel string  `json:"untertitel"`
	Folientext string  `json:"folientext"`
	Fragen     []Frage `json:"fragen"`
}

func (fb *Fragebogen) pruefen() error {
	if len(fb.Fragen) == 0 {
		return fmt.Errorf("keine Fragen")
	}
	ids := map[string]bool{}
	for i := range fb.Fragen {
		f := &fb.Fragen[i]
		switch f.Typ {
		case "abschnitt":
			continue
		case "skala":
			if f.bis() <= f.von() || f.bis()-f.von() > 10 {
				return fmt.Errorf("Frage %q: ungültige Skala", f.ID)
			}
		case "auswahl", "mehrfach":
			if len(f.Optionen) < 2 {
				return fmt.Errorf("Frage %q: mindestens zwei Optionen nötig", f.ID)
			}
		case "text":
		default:
			return fmt.Errorf("Frage %q: unbekannter Typ %q", f.ID, f.Typ)
		}
		if f.ID == "" || ids[f.ID] {
			return fmt.Errorf("jede Frage braucht eine eigene id (Problem bei %q)", f.Frage)
		}
		ids[f.ID] = true
	}
	if fb.Name == "" {
		fb.Name = fb.Titel
	}
	return nil
}

// Fragen ohne Abschnitte.
func (fb *Fragebogen) echteFragen() []Frage {
	var out []Frage
	for _, f := range fb.Fragen {
		if f.Typ != "abschnitt" {
			out = append(out, f)
		}
	}
	return out
}

type eintrag struct {
	Erst    float64        `json:"t"` // erste Abgabe (Unix-Zeit)
	Zuletzt float64        `json:"g"` // letzte Änderung
	A       map[string]any `json:"a"`
}

type datei struct {
	Kurs         string              `json:"kurs"`
	Fragebogen   string              `json:"fragebogen"`
	Antworten    map[string]*eintrag `json:"antworten"`
	Ausgeblendet []string            `json:"ausgeblendet"`
}

// Umfrage hält alle Antworten einer Gruppe mit einem Fragebogen.
type Umfrage struct {
	Kurs   string
	Bogen  *Fragebogen
	Code   string
	pfad   string
	salz   string
	mu     sync.Mutex
	daten  datei
	aus    map[string]bool
	signal chan struct{} // wird bei jeder Änderung geschlossen und ersetzt
	ende   chan struct{} // geschlossen, wenn eine andere Umfrage gestartet wird
}

func neueUmfrage(kurs string, bogen *Fragebogen, pfad, code string) (*Umfrage, error) {
	u := &Umfrage{
		Kurs: kurs, Bogen: bogen, Code: code, pfad: pfad, salz: zufall(12),
		aus: map[string]bool{}, signal: make(chan struct{}), ende: make(chan struct{}),
		daten: datei{Kurs: kurs, Fragebogen: bogen.ID, Antworten: map[string]*eintrag{}},
	}
	if b, err := os.ReadFile(pfad); err == nil {
		if err := json.Unmarshal(b, &u.daten); err != nil {
			return nil, fmt.Errorf("Datei %s ist beschädigt: %w", pfad, err)
		}
		if u.daten.Antworten == nil {
			u.daten.Antworten = map[string]*eintrag{}
		}
		for _, k := range u.daten.Ausgeblendet {
			u.aus[k] = true
		}
	}
	return u, nil
}

func (u *Umfrage) speichern() error {
	u.daten.Ausgeblendet = u.daten.Ausgeblendet[:0]
	for k := range u.aus {
		u.daten.Ausgeblendet = append(u.daten.Ausgeblendet, k)
	}
	sort.Strings(u.daten.Ausgeblendet)
	b, err := json.MarshalIndent(u.daten, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(u.pfad), 0o755); err != nil {
		return err
	}
	tmp := u.pfad + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, u.pfad)
}

// geaendert muss mit gehaltenem Lock aufgerufen werden.
func (u *Umfrage) geaendert() {
	if err := u.speichern(); err != nil {
		fmt.Println("  Fehler beim Speichern:", err)
	}
	close(u.signal)
	u.signal = make(chan struct{})
}

func (u *Umfrage) warteKanal() chan struct{} {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.signal
}

// Abgeben prüft die Antworten gegen den Fragebogen und speichert sie.
func (u *Umfrage) Abgeben(geraet string, roh map[string]json.RawMessage) bool {
	sauber := map[string]any{}
	for _, f := range u.Bogen.echteFragen() {
		r, ok := roh[f.ID]
		if !ok {
			continue
		}
		switch f.Typ {
		case "skala":
			var v int
			if json.Unmarshal(r, &v) == nil && v >= f.von() && v <= f.bis() {
				sauber[f.ID] = v
			}
		case "auswahl":
			var v string
			if json.Unmarshal(r, &v) == nil && enthaelt(f.Optionen, v) {
				sauber[f.ID] = v
			}
		case "mehrfach":
			var v []string
			if json.Unmarshal(r, &v) == nil {
				var gew []string
				for _, o := range f.Optionen {
					if enthaelt(v, o) {
						gew = append(gew, o)
					}
				}
				if len(gew) > 0 {
					sauber[f.ID] = gew
				}
			}
		case "text":
			var v string
			if json.Unmarshal(r, &v) == nil {
				v = strings.TrimSpace(v)
				if utf8.RuneCountInString(v) > maxText {
					v = string([]rune(v)[:maxText])
				}
				if v != "" {
					sauber[f.ID] = v
				}
			}
		}
	}
	if len(sauber) == 0 {
		return false
	}
	jetzt := float64(time.Now().UnixMilli()) / 1000
	u.mu.Lock()
	defer u.mu.Unlock()
	e := u.daten.Antworten[geraet]
	if e == nil {
		e = &eintrag{Erst: jetzt}
		u.daten.Antworten[geraet] = e
	}
	e.Zuletzt = jetzt
	e.A = sauber
	u.geaendert()
	return true
}

func (u *Umfrage) Eigene(geraet string) map[string]any {
	u.mu.Lock()
	defer u.mu.Unlock()
	if e := u.daten.Antworten[geraet]; e != nil {
		return e.A
	}
	return nil
}

func (u *Umfrage) oeffentlich(k string) string {
	h := sha256.Sum256([]byte(u.salz + k))
	return hex.EncodeToString(h[:8])
}

func (u *Umfrage) Umschalten(pub string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	for g := range u.daten.Antworten {
		for _, f := range u.Bogen.echteFragen() {
			if f.Typ != "text" {
				continue
			}
			k := g + ":" + f.ID
			if u.oeffentlich(k) == pub {
				if u.aus[k] {
					delete(u.aus, k)
				} else {
					u.aus[k] = true
				}
				u.geaendert()
				return true
			}
		}
	}
	return false
}

func (u *Umfrage) sortiert() []struct {
	g string
	e *eintrag
} {
	rows := make([]struct {
		g string
		e *eintrag
	}, 0, len(u.daten.Antworten))
	for g, e := range u.daten.Antworten {
		rows = append(rows, struct {
			g string
			e *eintrag
		}{g, e})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].e.Erst < rows[j].e.Erst })
	return rows
}

func zahl(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case float64:
		return int(x), true
	}
	return 0, false
}

func liste(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		var out []string
		for _, s := range x {
			if t, ok := s.(string); ok {
				out = append(out, t)
			}
		}
		return out
	}
	return nil
}

// Stand fasst alles für die Präsentation zusammen – ohne Geräte-IDs.
func (u *Umfrage) Stand() map[string]any {
	u.mu.Lock()
	defer u.mu.Unlock()
	rows := u.sortiert()
	gesamt := len(rows)
	fragen := map[string]any{}
	for _, f := range u.Bogen.echteFragen() {
		switch f.Typ {
		case "skala":
			c := make([]int, f.bis()-f.von()+1)
			for _, r := range rows {
				if v, ok := zahl(r.e.A[f.ID]); ok && v >= f.von() && v <= f.bis() {
					c[v-f.von()]++
				}
			}
			fragen[f.ID] = map[string]any{"counts": c}
		case "auswahl", "mehrfach":
			c := map[string]int{}
			for _, o := range f.Optionen {
				c[o] = 0
			}
			n := 0
			for _, r := range rows {
				if f.Typ == "auswahl" {
					if s, ok := r.e.A[f.ID].(string); ok {
						if _, gibt := c[s]; gibt {
							c[s]++
							n++
						}
					}
				} else if l := liste(r.e.A[f.ID]); len(l) > 0 {
					n++
					for _, o := range l {
						if _, gibt := c[o]; gibt {
							c[o]++
						}
					}
				}
			}
			fragen[f.ID] = map[string]any{"counts": c, "n": n}
		case "text":
			items := []map[string]any{}
			anzahl := 0
			for _, r := range rows {
				s, ok := r.e.A[f.ID].(string)
				if !ok || s == "" {
					continue
				}
				k := r.g + ":" + f.ID
				if !u.aus[k] {
					anzahl++
				}
				if gesamt >= minFreitext {
					items = append(items, map[string]any{"k": u.oeffentlich(k), "text": s, "t": r.e.Zuletzt, "aus": u.aus[k]})
				}
			}
			fragen[f.ID] = map[string]any{"items": items, "anzahl": anzahl, "gesperrt": gesamt < minFreitext}
		}
	}
	return map[string]any{"gesamt": gesamt, "minFreitext": minFreitext, "fragen": fragen}
}

// CSV: eine Zeile pro Person, Semikolon + BOM für Excel/LibreOffice.
func (u *Umfrage) CSV() []byte {
	u.mu.Lock()
	defer u.mu.Unlock()
	fr := u.Bogen.echteFragen()
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	w.Comma = ';'
	w.UseCRLF = true
	kopf := []string{"Nr", "Abgegeben"}
	for _, f := range fr {
		kopf = append(kopf, f.Frage)
	}
	_ = w.Write(kopf)
	zelle := func(s string) string {
		// Schutz vor Formeln in Tabellenprogrammen
		if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
			return "'" + s
		}
		return s
	}
	for i, r := range u.sortiert() {
		z := []string{fmt.Sprint(i + 1), time.UnixMilli(int64(r.e.Zuletzt * 1000)).Format("02.01.2006 15:04")}
		for _, f := range fr {
			v := r.e.A[f.ID]
			s := ""
			switch {
			case v == nil:
			case f.Typ == "mehrfach":
				s = strings.Join(liste(v), " | ")
			default:
				if n, ok := zahl(v); ok {
					s = fmt.Sprint(n)
				} else {
					s, _ = v.(string)
				}
				if f.Typ == "text" && s != "" && u.aus[r.g+":"+f.ID] {
					s = "[ausgeblendet] " + s
				}
			}
			z = append(z, zelle(s))
		}
		_ = w.Write(z)
	}
	w.Flush()
	return buf.Bytes()
}

func (u *Umfrage) Anzahl() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.daten.Antworten)
}

func enthaelt(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
