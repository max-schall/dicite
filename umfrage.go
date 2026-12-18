package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Freitext (und alles, woran man jemanden erkennen könnte) erscheint erst auf den
// Folien, wenn so viele Personen geantwortet haben. Ein Doppelklick auf die Folie
// hebt die Sperre für diese Frage auf.
const minFreitext = 5

const (
	maxText       = 600
	maxWort       = 30
	maxName       = 24
	maxFrage      = 300
	maxDatei      = 10 << 20 // 10 MB
	maxUploads    = 20       // pro Gerät und Umfrage
	maxRundeFrage = 10       // Fragen pro Gerät in einer Fragerunde
)

// Frage ist ein Eintrag eines Fragebogens. Typen:
//
//	skala, matrix, auswahl, mehrfach, rangfolge, punkte, nps, termin,
//	text, woerter, datei, fragerunde, abschnitt
//	(datum und uhrzeit gibt es nur noch für ältere Fragebögen)
//
// Fragen der Typen auswahl, mehrfach, skala und nps können sich verzweigen:
// Jeder Pfad gehört zu bestimmten Antworten und hat eigene Fragen (auch mit
// weiteren Verzweigungen). Danach geht es für alle gemeinsam weiter, außer ein
// Pfad endet den Fragebogen („Ende“).
type Frage struct {
	ID          string   `json:"id,omitempty"`
	Typ         string   `json:"typ"`
	Frage       string   `json:"frage,omitempty"`
	Titel       string   `json:"titel,omitempty"` // nur bei abschnitt
	Text        string   `json:"text,omitempty"`  // nur bei abschnitt
	Optionen    []string `json:"optionen,omitempty"`
	Zeilen      []string `json:"zeilen,omitempty"` // Aussagen einer Matrix
	Von         int      `json:"von,omitempty"`
	Bis         int      `json:"bis,omitempty"`
	Umgekehrt   bool     `json:"umgekehrt,omitempty"` // kleiner = besser (z. B. Noten)
	Links       string   `json:"links,omitempty"`
	Rechts      string   `json:"rechts,omitempty"`
	Darstellung string   `json:"darstellung,omitempty"` // matrix: "" (Balken) oder "zielscheibe"
	Anzahl      int      `json:"anzahl,omitempty"`      // woerter: Wörter pro Person
	Summe       int      `json:"summe,omitempty"`       // punkte: zu verteilende Punkte
	Pflicht     bool     `json:"pflicht,omitempty"`
	Richtig     []string `json:"richtig,omitempty"` // Quiz: richtige Antworten
	Pfade       []Pfad   `json:"pfade,omitempty"`   // Verzweigung

	// termin
	Termine     []Termin `json:"termine,omitempty"`     // vorgegebene Termine (optional)
	Dauer       int      `json:"dauer,omitempty"`       // Minuten (Standard 60)
	GanzeTage   bool     `json:"ganzeTage,omitempty"`   // nur Tage, keine Uhrzeiten
	Vorschlaege bool     `json:"vorschlaege,omitempty"` // eigene Zeiten trotz Vorgaben erlaubt
}

// Pfad ist ein Zweig einer Verzweigung.
type Pfad struct {
	Antworten []string `json:"antworten,omitempty"` // bei auswahl und mehrfach
	Werte     []int    `json:"werte,omitempty"`     // bei skala und nps
	Ende      bool     `json:"ende,omitempty"`      // nach diesem Zweig ist der Fragebogen fertig
	Fragen    []Frage  `json:"fragen"`
}

// Termin ist ein vorgegebener Termin; ohne Uhrzeit gilt der ganze Tag.
type Termin struct {
	Datum string `json:"datum"`
	Von   string `json:"von,omitempty"`
	Bis   string `json:"bis,omitempty"`
}

func (t Termin) schluessel() string {
	s := t.Datum
	if t.Von != "" {
		s += " " + t.Von
		if t.Bis != "" {
			s += "-" + t.Bis
		}
	}
	return s
}

func verzweigbar(typ string) bool {
	switch typ {
	case "auswahl", "mehrfach", "skala", "nps":
		return true
	}
	return false
}

func (f Frage) von() int {
	if f.Typ == "nps" {
		return 0
	}
	if f.Von == 0 && f.Bis == 0 {
		return 1
	}
	return f.Von
}

func (f Frage) bis() int {
	if f.Typ == "nps" {
		return 10
	}
	if f.Bis == 0 {
		return 5
	}
	return f.Bis
}

func (f Frage) anzahl() int {
	if f.Anzahl < 1 {
		return 3
	}
	return min(f.Anzahl, 5)
}

func (f Frage) summe() int {
	if f.Summe < 1 {
		return 100
	}
	return f.Summe
}

func (f Frage) dauer() int {
	if f.Dauer < 5 {
		return 60
	}
	return f.Dauer
}

// freieZeiten: Dürfen Teilnehmende eigene Zeiten eintragen?
func (f Frage) freieZeiten() bool { return len(f.Termine) == 0 || f.Vorschlaege }

func (f Frage) istQuizfrage() bool {
	return len(f.Richtig) > 0 && (f.Typ == "auswahl" || f.Typ == "mehrfach")
}

// passt: Gehört die Antwort a zu diesem Pfad?
func (p Pfad) passt(f Frage, a any) bool {
	switch f.Typ {
	case "auswahl":
		s, ok := a.(string)
		return ok && enthaelt(p.Antworten, s)
	case "mehrfach":
		for _, o := range liste(a) {
			if enthaelt(p.Antworten, o) {
				return true
			}
		}
	case "skala", "nps":
		if n, ok := zahl(a); ok {
			for _, w := range p.Werte {
				if w == n {
					return true
				}
			}
		}
	}
	return false
}

// Fragebogen ist eine JSON-Datei im Ordner „Fragen“ im Datenordner.
type Fragebogen struct {
	ID         string  `json:"-"`
	Name       string  `json:"name"`
	Art        string  `json:"art,omitempty"` // "" (anonyme Umfrage) oder "quiz"
	Titel      string  `json:"titel"`
	Untertitel string  `json:"untertitel"`
	Folientext string  `json:"folientext"`
	Fragen     []Frage `json:"fragen"`
}

func (fb *Fragebogen) quiz() bool { return fb.Art == "quiz" }

// alle: jeder Eintrag des Fragebogens, auch in Verzweigungen, in der Reihenfolge,
// in der er auf dem Handy erscheint.
func alle(l []Frage) []*Frage {
	var out []*Frage
	for i := range l {
		out = append(out, &l[i])
		for j := range l[i].Pfade {
			out = append(out, alle(l[i].Pfade[j].Fragen)...)
		}
	}
	return out
}

const maxTiefe = 6

func (fb *Fragebogen) pruefen() error {
	if len(fb.echteFragen()) == 0 {
		return fmt.Errorf("keine Fragen")
	}
	if fb.Art != "" && fb.Art != "quiz" {
		return fmt.Errorf("unbekannte Art %q", fb.Art)
	}
	ids := map[string]bool{}
	var pruefe func(l []Frage, tiefe int) error
	pruefe = func(l []Frage, tiefe int) error {
		if tiefe > maxTiefe {
			return fmt.Errorf("zu viele Verzweigungen ineinander (höchstens %d)", maxTiefe)
		}
		for i := range l {
			f := &l[i]
			if f.Typ == "abschnitt" {
				if f.ID == "" {
					f.ID = fmt.Sprintf("abschnitt-%d-%d", tiefe, i+1)
				}
				if ids[f.ID] {
					return fmt.Errorf("Zwischenüberschrift %q: id doppelt", f.Titel)
				}
				ids[f.ID] = true
				continue
			}
			switch f.Typ {
			case "skala", "matrix":
				if f.bis() <= f.von() || f.bis()-f.von() > 10 {
					return fmt.Errorf("Frage %q: ungültige Skala", f.ID)
				}
				if f.Typ == "matrix" && len(f.Zeilen) == 0 {
					return fmt.Errorf("Frage %q: mindestens eine Aussage nötig", f.ID)
				}
			case "auswahl", "mehrfach", "rangfolge", "punkte":
				if len(f.Optionen) < 2 {
					return fmt.Errorf("Frage %q: mindestens zwei Optionen nötig", f.ID)
				}
			case "termin":
				for _, t := range f.Termine {
					if !gueltigesDatum(t.Datum) || (t.Von != "" && !gueltigeZeit(t.Von)) || (t.Bis != "" && !gueltigeZeit(t.Bis)) {
						return fmt.Errorf("Frage %q: ungültiger Termin %q", f.Frage, t.schluessel())
					}
				}
			case "text", "woerter", "nps", "datum", "uhrzeit", "datei", "fragerunde":
			default:
				return fmt.Errorf("Frage %q: unbekannter Typ %q", f.ID, f.Typ)
			}
			if f.ID == "" || ids[f.ID] {
				return fmt.Errorf("jede Frage braucht eine eigene id (Problem bei %q)", f.Frage)
			}
			ids[f.ID] = true
			for _, r := range f.Richtig {
				if !enthaelt(f.Optionen, r) {
					return fmt.Errorf("Frage %q: richtige Antwort %q gibt es nicht", f.ID, r)
				}
			}
			if len(f.Pfade) > 0 && !verzweigbar(f.Typ) {
				return fmt.Errorf("Frage %q: diese Frageart kann sich nicht verzweigen", f.Frage)
			}
			for j, p := range f.Pfade {
				if len(p.Antworten)+len(p.Werte) == 0 {
					return fmt.Errorf("Frage %q: Zweig %d gehört zu keiner Antwort", f.Frage, j+1)
				}
				for _, o := range p.Antworten {
					if !enthaelt(f.Optionen, o) {
						return fmt.Errorf("Frage %q: Zweig mit unbekannter Antwort %q", f.Frage, o)
					}
				}
				for _, w := range p.Werte {
					if w < f.von() || w > f.bis() {
						return fmt.Errorf("Frage %q: Zweig mit Wert %d außerhalb der Skala", f.Frage, w)
					}
				}
				if err := pruefe(f.Pfade[j].Fragen, tiefe+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := pruefe(fb.Fragen, 0); err != nil {
		return err
	}
	if fb.Name == "" {
		fb.Name = fb.Titel
	}
	return nil
}

// Fragen ohne Abschnitte, auch die in Verzweigungen.
func (fb *Fragebogen) echteFragen() []Frage {
	var out []Frage
	for _, f := range alle(fb.Fragen) {
		if f.Typ != "abschnitt" {
			out = append(out, *f)
		}
	}
	return out
}

// sichtbar wertet die Verzweigungen aus: welche Einträge sieht jemand mit diesen
// Antworten? (Gleiche Regel wie im Handy-Formular.)
func (fb *Fragebogen) sichtbar(a map[string]any) map[string]bool {
	vis := map[string]bool{}
	var gehe func(l []Frage) bool // false: Fragebogen ist zu Ende
	gehe = func(l []Frage) bool {
		for _, f := range l {
			vis[f.ID] = true
			ende := false
			for _, p := range f.Pfade {
				if p.passt(f, a[f.ID]) {
					if !gehe(p.Fragen) {
						return false
					}
					ende = ende || p.Ende
				}
			}
			if ende {
				return false
			}
		}
		return true
	}
	gehe(fb.Fragen)
	return vis
}

// fuerTeilnehmende: die Fragen ohne die richtigen Quiz-Antworten.
func (fb *Fragebogen) fuerTeilnehmende() []Frage {
	var kopie func(l []Frage) []Frage
	kopie = func(l []Frage) []Frage {
		out := make([]Frage, len(l))
		for i, f := range l {
			f.Richtig = nil
			if len(f.Pfade) > 0 {
				pf := make([]Pfad, len(f.Pfade))
				for j, p := range f.Pfade {
					p.Fragen = kopie(p.Fragen)
					pf[j] = p
				}
				f.Pfade = pf
			}
			out[i] = f
		}
		return out
	}
	return kopie(fb.Fragen)
}

func (fb *Fragebogen) frage(id string) *Frage {
	for _, f := range alle(fb.Fragen) {
		if f.ID == id && f.Typ != "abschnitt" {
			return f
		}
	}
	return nil
}

func gueltigesDatum(s string) bool {
	if !datumMuster.MatchString(s) {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func gueltigeZeit(s string) bool {
	if s == "24:00" {
		return true
	}
	if !zeitMuster.MatchString(s) {
		return false
	}
	_, err := time.Parse("15:04", s)
	return err == nil
}

func minuten(s string) int {
	if s == "24:00" {
		return 24 * 60
	}
	t, _ := time.Parse("15:04", s)
	return t.Hour()*60 + t.Minute()
}

type eintrag struct {
	Erst    float64        `json:"t"`           // erste Abgabe (Unix-Zeit)
	Zuletzt float64        `json:"g"`           // letzte Änderung
	Name    string         `json:"n,omitempty"` // nur im Quiz
	A       map[string]any `json:"a"`
}

// Eine Frage aus der Fragerunde (Q&A).
type rundenFrage struct {
	K       string   `json:"k"`
	Text    string   `json:"text"`
	T       float64  `json:"t"`
	Von     string   `json:"von"`
	Stimmen []string `json:"stimmen"`
}

type dateiInfo struct {
	Frage string  `json:"f"`
	Datei string  `json:"datei"` // Dateiname im Ordner „Dateien/<Gruppe>“
	Typ   string  `json:"typ"`
	T     float64 `json:"t"`
}

type datei struct {
	Kurs         string                    `json:"kurs"`
	Fragebogen   string                    `json:"fragebogen"`
	Antworten    map[string]*eintrag       `json:"antworten"`
	Ausgeblendet []string                  `json:"ausgeblendet"`
	Freigegeben  []string                  `json:"freigegeben,omitempty"`
	Fragerunde   map[string][]*rundenFrage `json:"fragerunde,omitempty"`
	Dateien      map[string]*dateiInfo     `json:"dateien,omitempty"`
}

// Umfrage hält alle Antworten einer Gruppe mit einem Fragebogen.
type Umfrage struct {
	Kurs    string
	Bogen   *Fragebogen
	Code    string
	pfad    string
	salz    string
	mu      sync.Mutex
	daten   datei
	aus     map[string]bool // ausgeblendete Antworten
	frei    map[string]bool // Fragen, deren Fünf-Antworten-Sperre aufgehoben ist
	uploads map[string]int
	vorher  map[string]any // Ergebnis der letzten Runde (zum Vergleich)
	signal  chan struct{}  // wird bei jeder Änderung geschlossen und ersetzt
	ende    chan struct{}  // geschlossen, wenn eine andere Umfrage gestartet wird
}

func neueUmfrage(kurs string, bogen *Fragebogen, pfad, code string) (*Umfrage, error) {
	u := &Umfrage{
		Kurs: kurs, Bogen: bogen, Code: code, pfad: pfad, salz: zufall(12),
		aus: map[string]bool{}, frei: map[string]bool{}, uploads: map[string]int{},
		signal: make(chan struct{}), ende: make(chan struct{}),
		daten: datei{Kurs: kurs, Fragebogen: bogen.ID},
	}
	if b, err := os.ReadFile(pfad); err == nil {
		if err := json.Unmarshal(b, &u.daten); err != nil {
			return nil, fmt.Errorf("Datei %s ist beschädigt: %w", pfad, err)
		}
	}
	u.vorbereiten()
	u.vorher = letzteRunde(pfad, bogen)
	return u, nil
}

func (u *Umfrage) vorbereiten() {
	if u.daten.Antworten == nil {
		u.daten.Antworten = map[string]*eintrag{}
	}
	if u.daten.Fragerunde == nil {
		u.daten.Fragerunde = map[string][]*rundenFrage{}
	}
	if u.daten.Dateien == nil {
		u.daten.Dateien = map[string]*dateiInfo{}
	}
	for _, k := range u.daten.Ausgeblendet {
		u.aus[k] = true
	}
	for _, k := range u.daten.Freigegeben {
		u.frei[k] = true
	}
}

// letzteRunde lädt die zuletzt archivierte Runde derselben Gruppe („Neue Runde beginnen“).
func letzteRunde(pfad string, bogen *Fragebogen) map[string]any {
	alte, _ := filepath.Glob(strings.TrimSuffix(pfad, ".json") + "--archiv-*.json.bak")
	if len(alte) == 0 {
		return nil
	}
	sort.Strings(alte)
	p := alte[len(alte)-1]
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	v := &Umfrage{Bogen: bogen, aus: map[string]bool{}, frei: map[string]bool{}}
	if json.Unmarshal(b, &v.daten) != nil {
		return nil
	}
	v.vorbereiten()
	if len(v.daten.Antworten) == 0 {
		return nil
	}
	st := v.stand(false)
	name := filepath.Base(p)
	if i := strings.LastIndex(name, "--archiv-"); i >= 0 {
		if t, err := time.Parse("2006-01-02-150405", strings.TrimSuffix(name[i+len("--archiv-"):], ".json.bak")); err == nil {
			st["datum"] = t.Format("02.01.2006")
		}
	}
	return st
}

func (u *Umfrage) speichern() error {
	u.daten.Ausgeblendet = schluesselListe(u.aus)
	u.daten.Freigegeben = schluesselListe(u.frei)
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

func schluesselListe(m map[string]bool) []string {
	out := []string{}
	for k, an := range m {
		if an {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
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

var (
	datumMuster = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	zeitMuster  = regexp.MustCompile(`^\d{2}:\d{2}$`)
)

func kuerzen(s string, n int) string {
	if utf8.RuneCountInString(s) > n {
		return string([]rune(s)[:n])
	}
	return s
}

// wert prüft eine Antwort gegen die Frage. Muss mit gehaltenem Lock aufgerufen werden.
func (u *Umfrage) wert(f Frage, r json.RawMessage) (any, bool) {
	switch f.Typ {
	case "skala", "nps":
		var v int
		if json.Unmarshal(r, &v) == nil && v >= f.von() && v <= f.bis() {
			return v, true
		}
	case "auswahl":
		var v string
		if json.Unmarshal(r, &v) == nil && enthaelt(f.Optionen, v) {
			return v, true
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
				return gew, true
			}
		}
	case "text":
		var v string
		if json.Unmarshal(r, &v) == nil {
			if v = kuerzen(strings.TrimSpace(v), maxText); v != "" {
				return v, true
			}
		}
	case "woerter":
		var v []string
		if json.Unmarshal(r, &v) == nil {
			var out []string
			for _, w := range v {
				w = kuerzen(strings.Join(strings.Fields(w), " "), maxWort)
				dabei := false
				for _, x := range out {
					dabei = dabei || strings.EqualFold(x, w)
				}
				if w != "" && !dabei && len(out) < f.anzahl() {
					out = append(out, w)
				}
			}
			if len(out) > 0 {
				return out, true
			}
		}
	case "matrix":
		var v map[string]int
		if json.Unmarshal(r, &v) == nil {
			out := map[string]int{}
			for _, z := range f.Zeilen {
				if x, ok := v[z]; ok && x >= f.von() && x <= f.bis() {
					out[z] = x
				}
			}
			if len(out) > 0 {
				return out, true
			}
		}
	case "rangfolge":
		var v []string
		if json.Unmarshal(r, &v) == nil && len(v) == len(f.Optionen) {
			gesehen := map[string]bool{}
			for _, o := range v {
				if !enthaelt(f.Optionen, o) || gesehen[o] {
					return nil, false
				}
				gesehen[o] = true
			}
			return v, true
		}
	case "punkte":
		var v map[string]int
		if json.Unmarshal(r, &v) == nil {
			out, summe := map[string]int{}, 0
			for _, o := range f.Optionen {
				x := v[o]
				if x < 0 {
					return nil, false
				}
				if x > 0 {
					out[o] = x
					summe += x
				}
			}
			if summe == f.summe() {
				return out, true
			}
		}
	case "datum", "uhrzeit":
		var v string
		if json.Unmarshal(r, &v) == nil {
			if (f.Typ == "datum" && gueltigesDatum(v)) || (f.Typ == "uhrzeit" && v != "24:00" && gueltigeZeit(v)) {
				return v, true
			}
		}
	case "termin":
		var v terminAntwort
		if json.Unmarshal(r, &v) != nil {
			return nil, false
		}
		out := terminAntwort{K: map[string]string{}}
		for _, t := range f.Termine {
			switch x := v.K[t.schluessel()]; x {
			case "ja", "vielleicht", "nein":
				out.K[t.schluessel()] = x
			}
		}
		if f.freieZeiten() {
			for _, z := range v.Z {
				if len(out.Z) >= maxZeitraeume || !gueltigesDatum(z.D) {
					continue
				}
				if f.GanzeTage {
					z.V, z.B = "", ""
				} else if !gueltigeZeit(z.V) || !gueltigeZeit(z.B) || minuten(z.V) >= minuten(z.B) {
					continue
				}
				doppelt := false
				for _, x := range out.Z {
					doppelt = doppelt || x == z
				}
				if !doppelt {
					out.Z = append(out.Z, z)
				}
			}
		}
		if len(out.K)+len(out.Z) == 0 {
			return nil, false
		}
		if len(out.K) == 0 {
			out.K = nil
		}
		return out, true
	case "datei":
		var v string
		if json.Unmarshal(r, &v) == nil {
			if d := u.daten.Dateien[v]; d != nil && d.Frage == f.ID {
				return v, true
			}
		}
	}
	return nil, false
}

const maxZeitraeume = 20

type zeitraum struct {
	D string `json:"d"`           // Datum
	V string `json:"v,omitempty"` // von
	B string `json:"b,omitempty"` // bis
}

type terminAntwort struct {
	K map[string]string `json:"k,omitempty"` // vorgegebener Termin → ja / vielleicht / nein
	Z []zeitraum        `json:"z,omitempty"` // eigene freie Zeiten
}

// alsTermin liest eine gespeicherte Antwort (nach dem Laden aus der Datei ist sie eine map).
func alsTermin(v any) terminAntwort {
	var t terminAntwort
	if x, ok := v.(terminAntwort); ok {
		return x
	}
	if b, err := json.Marshal(v); err == nil {
		_ = json.Unmarshal(b, &t)
	}
	return t
}

func uhr(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// terminStand wertet eine Terminfindung aus: Stimmen zu den vorgegebenen Terminen und
// die Zeitfenster, in denen die meisten am Stück Zeit haben.
func terminStand(f Frage, rows []zeile) map[string]any {
	type zaehler struct{ ja, vielleicht, nein int }
	kz := map[string]*zaehler{}
	for _, t := range f.Termine {
		kz[t.schluessel()] = &zaehler{}
	}
	n, vorschlagende := 0, 0
	tage := map[string]map[string]bool{}   // Datum → Personen (ganze Tage)
	frei := map[string]map[string][]bool{} // Datum → Person → freie Viertelstunden
	for _, r := range rows {
		v, ok := r.e.A[f.ID]
		if !ok {
			continue
		}
		t := alsTermin(v)
		if len(t.K)+len(t.Z) == 0 {
			continue
		}
		n++
		for k, x := range t.K {
			if z := kz[k]; z != nil {
				switch x {
				case "ja":
					z.ja++
				case "vielleicht":
					z.vielleicht++
				case "nein":
					z.nein++
				}
			}
		}
		if len(t.Z) > 0 {
			vorschlagende++
		}
		for _, z := range t.Z {
			if f.GanzeTage {
				if tage[z.D] == nil {
					tage[z.D] = map[string]bool{}
				}
				tage[z.D][r.g] = true
				continue
			}
			if frei[z.D] == nil {
				frei[z.D] = map[string][]bool{}
			}
			if frei[z.D][r.g] == nil {
				frei[z.D][r.g] = make([]bool, 96)
			}
			for i := (minuten(z.V) + 14) / 15; i < minuten(z.B)/15; i++ {
				frei[z.D][r.g][i] = true
			}
		}
	}
	termine := []map[string]any{}
	for _, t := range f.Termine {
		z := kz[t.schluessel()]
		termine = append(termine, map[string]any{"k": t.schluessel(), "datum": t.Datum, "von": t.Von, "bis": t.Bis,
			"ja": z.ja, "vielleicht": z.vielleicht, "nein": z.nein})
	}
	fenster := []map[string]any{}
	if f.GanzeTage {
		for d, p := range tage {
			fenster = append(fenster, map[string]any{"datum": d, "n": len(p)})
		}
		sort.Slice(fenster, func(i, j int) bool {
			if fenster[i]["n"].(int) != fenster[j]["n"].(int) {
				return fenster[i]["n"].(int) > fenster[j]["n"].(int)
			}
			return fenster[i]["datum"].(string) < fenster[j]["datum"].(string)
		})
	} else {
		type spanne struct {
			d          string
			start, end int // Viertelstunden
			n          int
		}
		var spannen []spanne
		L := (f.dauer() + 14) / 15
		for d, personen := range frei {
			// w[s]: Wie viele haben ab s die ganze Dauer am Stück frei?
			w := make([]int, 96)
			maxN := 0
			for s := 0; s+L <= 96; s++ {
				for _, slots := range personen {
					ok := true
					for i := s; i < s+L && ok; i++ {
						ok = slots[i]
					}
					if ok {
						w[s]++
					}
				}
				maxN = max(maxN, w[s])
			}
			var gewaehlt []spanne
			for k := maxN; k >= 1; k-- {
				for s := 0; s+L <= 96; {
					if w[s] < k {
						s++
						continue
					}
					e := s
					for e+1+L <= 96 && w[e+1] >= k {
						e++
					}
					sp := spanne{d, s, e + L, k}
					// Mit weniger Personen wird ein Fenster nur länger; gleich lange Fenster nur einmal
					doppelt := false
					for _, g := range gewaehlt {
						doppelt = doppelt || (g.start == sp.start && g.end == sp.end)
					}
					if !doppelt {
						gewaehlt = append(gewaehlt, sp)
					}
					s = e + 1
				}
			}
			spannen = append(spannen, gewaehlt...)
		}
		// Nur Fenster, in denen mindestens halb so viele können wie im besten
		maxN := 0
		for _, sp := range spannen {
			maxN = max(maxN, sp.n)
		}
		spannen = slices.DeleteFunc(spannen, func(sp spanne) bool { return 2*sp.n < maxN })
		sort.Slice(spannen, func(i, j int) bool {
			a, b := spannen[i], spannen[j]
			if a.n != b.n {
				return a.n > b.n
			}
			if a.end-a.start != b.end-b.start {
				return a.end-a.start > b.end-b.start
			}
			if a.d != b.d {
				return a.d < b.d
			}
			return a.start < b.start
		})
		for _, sp := range spannen {
			fenster = append(fenster, map[string]any{"datum": sp.d, "von": uhr(sp.start * 15), "bis": uhr(sp.end * 15), "n": sp.n})
		}
	}
	if len(fenster) > 8 {
		fenster = fenster[:8]
	}
	return map[string]any{"n": n, "termine": termine, "fenster": fenster, "vorschlagende": vorschlagende}
}

// terminText für die CSV-Datei.
func terminText(f Frage, v any) string {
	t := alsTermin(v)
	var teile []string
	for _, x := range f.Termine {
		if s := t.K[x.schluessel()]; s != "" {
			teile = append(teile, terminAnzeige(x.Datum, x.Von, x.Bis)+": "+s)
		}
	}
	for _, z := range t.Z {
		teile = append(teile, "frei "+terminAnzeige(z.D, z.V, z.B))
	}
	return strings.Join(teile, " | ")
}

func terminAnzeige(d, v, b string) string {
	s := d
	if t, err := time.Parse("2006-01-02", d); err == nil {
		s = t.Format("02.01.2006")
	}
	if v != "" {
		s += " " + v
		if b != "" {
			s += "–" + b
		}
	}
	return s
}

// Abgeben prüft die Antworten gegen den Fragebogen und speichert sie.
func (u *Umfrage) Abgeben(geraet, name string, roh map[string]json.RawMessage) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	sauber := map[string]any{}
	for _, f := range u.Bogen.echteFragen() {
		if r, ok := roh[f.ID]; ok {
			if v, ok := u.wert(f, r); ok {
				sauber[f.ID] = v
			}
		}
	}
	vis := u.Bogen.sichtbar(sauber)
	for id := range sauber {
		if !vis[id] {
			delete(sauber, id)
		}
	}
	for _, f := range u.Bogen.echteFragen() {
		if !f.Pflicht || !vis[f.ID] || f.Typ == "fragerunde" {
			continue
		}
		v, ok := sauber[f.ID]
		if m, ist := v.(map[string]int); ist && f.Typ == "matrix" && len(m) < len(f.Zeilen) {
			ok = false
		}
		if !ok {
			return fmt.Errorf("Bitte beantworte die Pflichtfrage „%s“.", f.Frage)
		}
	}
	if u.Bogen.quiz() {
		name = kuerzen(strings.Join(strings.Fields(name), " "), maxName)
		if name == "" {
			return errors.New("Bitte gib einen Namen ein.")
		}
	} else {
		name = "" // Namen gibt es nur im Quiz
	}
	if len(sauber) == 0 {
		return errors.New("Bitte beantworte mindestens eine Frage.")
	}
	jetzt := float64(time.Now().UnixMilli()) / 1000
	e := u.daten.Antworten[geraet]
	if e == nil {
		e = &eintrag{Erst: jetzt}
		u.daten.Antworten[geraet] = e
	}
	e.Zuletzt = jetzt
	e.Name = name
	e.A = sauber
	u.geaendert()
	return nil
}

func (u *Umfrage) Eigene(geraet string) (map[string]any, string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if e := u.daten.Antworten[geraet]; e != nil {
		return e.A, e.Name
	}
	return nil, ""
}

func (u *Umfrage) oeffentlich(k string) string {
	h := sha256.Sum256([]byte(u.salz + k))
	return hex.EncodeToString(h[:8])
}

// schluessel: alles, was sich auf den Folien ausblenden lässt.
func (u *Umfrage) schluessel() []string {
	var out []string
	for _, f := range u.Bogen.echteFragen() {
		switch f.Typ {
		case "text", "datei":
			for g, e := range u.daten.Antworten {
				if e.A[f.ID] != nil {
					out = append(out, g+":"+f.ID)
				}
			}
		case "woerter":
			for _, e := range u.daten.Antworten {
				for _, w := range liste(e.A[f.ID]) {
					out = append(out, "w:"+f.ID+":"+strings.ToLower(w))
				}
			}
		case "fragerunde":
			for _, q := range u.daten.Fragerunde[f.ID] {
				out = append(out, "q:"+f.ID+":"+q.K)
			}
		}
	}
	return out
}

func (u *Umfrage) Umschalten(pub string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, k := range u.schluessel() {
		if u.oeffentlich(k) == pub {
			u.aus[k] = !u.aus[k]
			u.geaendert()
			return true
		}
	}
	return false
}

// Freigeben hebt die Fünf-Antworten-Sperre einer Frage auf (oder setzt sie wieder).
func (u *Umfrage) Freigeben(id string) (bool, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.Bogen.frage(id) == nil {
		return false, false
	}
	u.frei[id] = !u.frei[id]
	u.geaendert()
	return u.frei[id], true
}

// ---------- Fragerunde (Fragen stellen und abstimmen) ----------

func (u *Umfrage) rundenFrage(id string) bool {
	f := u.Bogen.frage(id)
	return f != nil && f.Typ == "fragerunde"
}

func (u *Umfrage) FrageStellen(geraet, id, text string) error {
	text = kuerzen(strings.TrimSpace(text), maxFrage)
	if text == "" {
		return errors.New("Bitte eine Frage eingeben.")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.rundenFrage(id) {
		return errors.New("Diese Fragerunde gibt es nicht.")
	}
	n := 0
	for _, q := range u.daten.Fragerunde[id] {
		if q.Von == geraet {
			n++
		}
	}
	if n >= maxRundeFrage {
		return fmt.Errorf("Du hast schon %d Fragen gestellt.", maxRundeFrage)
	}
	u.daten.Fragerunde[id] = append(u.daten.Fragerunde[id], &rundenFrage{
		K: zufall(10), Text: text, T: float64(time.Now().UnixMilli()) / 1000, Von: geraet, Stimmen: []string{},
	})
	u.geaendert()
	return nil
}

func (u *Umfrage) Abstimmen(geraet, id, k string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.rundenFrage(id) {
		return false
	}
	for _, q := range u.daten.Fragerunde[id] {
		if q.K != k {
			continue
		}
		if i := index(q.Stimmen, geraet); i >= 0 {
			q.Stimmen = append(q.Stimmen[:i], q.Stimmen[i+1:]...)
		} else {
			q.Stimmen = append(q.Stimmen, geraet)
		}
		u.geaendert()
		return true
	}
	return false
}

// rundenPersonen: alle, die abgegeben oder in dieser Fragerunde gefragt haben.
func (u *Umfrage) rundenPersonen(id string) int {
	p := map[string]bool{}
	for g := range u.daten.Antworten {
		p[g] = true
	}
	for _, q := range u.daten.Fragerunde[id] {
		p[q.Von] = true
	}
	return len(p)
}

func sortiereRunde(l []*rundenFrage) []*rundenFrage {
	l = append([]*rundenFrage(nil), l...)
	sort.SliceStable(l, func(i, j int) bool {
		if len(l[i].Stimmen) != len(l[j].Stimmen) {
			return len(l[i].Stimmen) > len(l[j].Stimmen)
		}
		return l[i].T < l[j].T
	})
	return l
}

// Fragerunde liefert die Liste für ein Handy (ausgeblendete fehlen).
func (u *Umfrage) Fragerunde(geraet, id string) (map[string]any, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.rundenFrage(id) {
		return nil, false
	}
	n := u.rundenPersonen(id)
	gesperrt := n < minFreitext && !u.frei[id]
	items := []map[string]any{}
	for _, q := range sortiereRunde(u.daten.Fragerunde[id]) {
		if u.aus["q:"+id+":"+q.K] || (gesperrt && q.Von != geraet) {
			continue
		}
		items = append(items, map[string]any{
			"k": q.K, "text": q.Text, "stimmen": len(q.Stimmen), "meine": index(q.Stimmen, geraet) >= 0, "eigene": q.Von == geraet,
		})
	}
	return map[string]any{"items": items, "gesperrt": gesperrt, "fehlt": minFreitext - n}, true
}

// ---------- Dateien ----------

func (u *Umfrage) dateiOrdner() string {
	return filepath.Join(filepath.Dir(filepath.Dir(u.pfad)), "Dateien", strings.TrimSuffix(filepath.Base(u.pfad), ".json"))
}

var endungMuster = regexp.MustCompile(`^[a-z0-9]{1,8}$`)

// DateiSpeichern legt eine hochgeladene Datei ab und gibt ihr Kennzeichen zurück.
// Der ursprüngliche Dateiname wird nicht gespeichert (er könnte die Person verraten).
func (u *Umfrage) DateiSpeichern(geraet, id, endung string, r io.Reader) (string, error) {
	u.mu.Lock()
	f := u.Bogen.frage(id)
	if f == nil || f.Typ != "datei" {
		u.mu.Unlock()
		return "", errors.New("Diese Frage gibt es nicht.")
	}
	if u.uploads[geraet] >= maxUploads {
		u.mu.Unlock()
		return "", errors.New("Zu viele Dateien von diesem Gerät.")
	}
	u.uploads[geraet]++
	u.mu.Unlock()

	b, err := io.ReadAll(io.LimitReader(r, maxDatei+1))
	if err != nil {
		return "", errors.New("Hochladen abgebrochen.")
	}
	if len(b) == 0 {
		return "", errors.New("Die Datei ist leer.")
	}
	if len(b) > maxDatei {
		return "", errors.New("Die Datei ist größer als 10 MB.")
	}
	endung = strings.ToLower(endung)
	if !endungMuster.MatchString(endung) {
		endung = "bin"
	}
	token := zufall(12)
	name := token + "." + endung
	ordner := u.dateiOrdner()
	if err := os.MkdirAll(ordner, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(ordner, name), b, 0o644); err != nil {
		return "", err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.daten.Dateien[token] = &dateiInfo{Frage: id, Datei: name, Typ: http.DetectContentType(b), T: float64(time.Now().UnixMilli()) / 1000}
	u.geaendert()
	return token, nil
}

func (u *Umfrage) DateiPfad(token string) (string, string, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	d := u.daten.Dateien[token]
	if d == nil {
		return "", "", false
	}
	return filepath.Join(u.dateiOrdner(), d.Datei), d.Typ, true
}

func istBild(typ string) bool {
	switch typ {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return false
}

// ---------- Auswertung ----------

type zeile struct {
	g string
	e *eintrag
}

func (u *Umfrage) sortiert() []zeile {
	rows := make([]zeile, 0, len(u.daten.Antworten))
	for g, e := range u.daten.Antworten {
		rows = append(rows, zeile{g, e})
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

func zahlen(v any) map[string]int {
	switch x := v.(type) {
	case map[string]int:
		return x
	case map[string]any:
		out := map[string]int{}
		for k, w := range x {
			if n, ok := zahl(w); ok {
				out[k] = n
			}
		}
		return out
	}
	return nil
}

func (u *Umfrage) punkte(e *eintrag) int {
	p := 0
	for _, f := range u.Bogen.echteFragen() {
		if !f.istQuizfrage() {
			continue
		}
		switch f.Typ {
		case "auswahl":
			if s, ok := e.A[f.ID].(string); ok && enthaelt(f.Richtig, s) {
				p++
			}
		case "mehrfach":
			l := liste(e.A[f.ID])
			gleich := len(l) == len(f.Richtig)
			for _, o := range l {
				gleich = gleich && enthaelt(f.Richtig, o)
			}
			if gleich {
				p++
			}
		}
	}
	return p
}

func (u *Umfrage) maxPunkte() int {
	n := 0
	for _, f := range u.Bogen.echteFragen() {
		if f.istQuizfrage() {
			n++
		}
	}
	return n
}

// Stand fasst alles für die Präsentation zusammen – ohne Geräte-IDs.
func (u *Umfrage) Stand() map[string]any {
	u.mu.Lock()
	defer u.mu.Unlock()
	st := u.stand(true)
	if u.vorher != nil {
		st["vorher"] = u.vorher
	}
	return st
}

func (u *Umfrage) stand(voll bool) map[string]any {
	rows := u.sortiert()
	gesamt := len(rows)
	gesperrt := func(id string, n int) bool { return n < minFreitext && !u.frei[id] }
	fragen := map[string]any{}
	for _, f := range u.Bogen.echteFragen() {
		switch f.Typ {
		case "skala", "nps":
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
		case "matrix":
			z := map[string][]int{}
			for _, s := range f.Zeilen {
				z[s] = make([]int, f.bis()-f.von()+1)
			}
			n := 0
			for _, r := range rows {
				m := zahlen(r.e.A[f.ID])
				if len(m) > 0 {
					n++
				}
				for k, x := range m {
					if c, ok := z[k]; ok && x >= f.von() && x <= f.bis() {
						c[x-f.von()]++
					}
				}
			}
			fragen[f.ID] = map[string]any{"zeilen": z, "n": n}
		case "rangfolge":
			pkt, plaetze, n := map[string]int{}, map[string]int{}, 0
			for _, o := range f.Optionen {
				pkt[o] = 0
			}
			for _, r := range rows {
				l := liste(r.e.A[f.ID])
				if len(l) != len(f.Optionen) {
					continue
				}
				n++
				for i, o := range l {
					if _, gibt := pkt[o]; gibt {
						pkt[o] += len(l) - i
						plaetze[o] += i + 1
					}
				}
			}
			platz := map[string]float64{}
			for o, s := range plaetze {
				platz[o] = float64(s) / float64(n)
			}
			fragen[f.ID] = map[string]any{"punkte": pkt, "platz": platz, "n": n}
		case "punkte":
			s, n := map[string]int{}, 0
			for _, o := range f.Optionen {
				s[o] = 0
			}
			for _, r := range rows {
				m := zahlen(r.e.A[f.ID])
				if len(m) > 0 {
					n++
				}
				for k, x := range m {
					if _, gibt := s[k]; gibt {
						s[k] += x
					}
				}
			}
			fragen[f.ID] = map[string]any{"summe": s, "n": n}
		case "termin":
			fragen[f.ID] = terminStand(f, rows)
		case "datum", "uhrzeit":
			c, n := map[string]int{}, 0
			for _, r := range rows {
				if s, ok := r.e.A[f.ID].(string); ok && s != "" {
					c[s]++
					n++
				}
			}
			fragen[f.ID] = map[string]any{"counts": c, "n": n}
		case "text", "datei":
			items := []map[string]any{}
			anzahl := 0
			gs := gesperrt(f.ID, gesamt)
			for _, r := range rows {
				s, ok := r.e.A[f.ID].(string)
				if !ok || s == "" {
					continue
				}
				k := r.g + ":" + f.ID
				if !u.aus[k] {
					anzahl++
				}
				if !voll || gs {
					continue
				}
				it := map[string]any{"k": u.oeffentlich(k), "t": r.e.Zuletzt, "aus": u.aus[k]}
				if f.Typ == "text" {
					it["text"] = s
				} else if d := u.daten.Dateien[s]; d != nil {
					it["url"] = "/api/datei/" + s
					it["bild"] = istBild(d.Typ)
					it["pdf"] = d.Typ == "application/pdf"
				} else {
					continue
				}
				items = append(items, it)
			}
			fragen[f.ID] = map[string]any{"items": items, "anzahl": anzahl, "gesperrt": gs, "fehlt": minFreitext - gesamt, "frei": u.frei[f.ID]}
		case "woerter":
			type wort struct {
				anzeige string
				n       int
			}
			m, reihe, personen := map[string]*wort{}, []string{}, 0
			for _, r := range rows {
				l := liste(r.e.A[f.ID])
				if len(l) > 0 {
					personen++
				}
				for _, w := range l {
					key := strings.ToLower(w)
					if m[key] == nil {
						m[key] = &wort{anzeige: w}
						reihe = append(reihe, key)
					}
					m[key].n++
				}
			}
			gs := gesperrt(f.ID, gesamt)
			items := []map[string]any{}
			if voll && !gs {
				sort.SliceStable(reihe, func(i, j int) bool { return m[reihe[i]].n > m[reihe[j]].n })
				for _, key := range reihe {
					k := "w:" + f.ID + ":" + key
					items = append(items, map[string]any{"k": u.oeffentlich(k), "w": m[key].anzeige, "n": m[key].n, "aus": u.aus[k]})
				}
			}
			fragen[f.ID] = map[string]any{"woerter": items, "anzahl": personen, "gesperrt": gs, "fehlt": minFreitext - gesamt, "frei": u.frei[f.ID]}
		case "fragerunde":
			n := u.rundenPersonen(f.ID)
			gs := gesperrt(f.ID, n)
			items, anzahl := []map[string]any{}, 0
			for _, q := range sortiereRunde(u.daten.Fragerunde[f.ID]) {
				k := "q:" + f.ID + ":" + q.K
				if !u.aus[k] {
					anzahl++
				}
				if voll && !gs {
					items = append(items, map[string]any{"k": u.oeffentlich(k), "text": q.Text, "stimmen": len(q.Stimmen), "t": q.T, "aus": u.aus[k]})
				}
			}
			fragen[f.ID] = map[string]any{"items": items, "anzahl": anzahl, "gesperrt": gs, "fehlt": minFreitext - n, "frei": u.frei[f.ID]}
		}
	}
	out := map[string]any{"gesamt": gesamt, "minFreitext": minFreitext, "fragen": fragen}
	if u.Bogen.quiz() && voll {
		liste := []map[string]any{}
		for _, r := range rows {
			if r.e.Name != "" {
				liste = append(liste, map[string]any{"name": r.e.Name, "punkte": u.punkte(r.e), "zeit": r.e.Zuletzt})
			}
		}
		sort.SliceStable(liste, func(i, j int) bool {
			if liste[i]["punkte"].(int) != liste[j]["punkte"].(int) {
				return liste[i]["punkte"].(int) > liste[j]["punkte"].(int)
			}
			return liste[i]["zeit"].(float64) < liste[j]["zeit"].(float64)
		})
		out["bestenliste"] = liste
		out["maxPunkte"] = u.maxPunkte()
	}
	return out
}

// CSV: eine Zeile pro Person, Semikolon + BOM für Excel/LibreOffice.
// Fragen aus Fragerunden folgen als eigene Tabelle darunter.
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
	if u.Bogen.quiz() {
		kopf = append(kopf, "Name", fmt.Sprintf("Punkte (von %d)", u.maxPunkte()))
	}
	for _, f := range fr {
		switch f.Typ {
		case "fragerunde":
		case "matrix":
			for _, z := range f.Zeilen {
				kopf = append(kopf, f.Frage+" – "+z)
			}
		default:
			kopf = append(kopf, f.Frage)
		}
	}
	_ = w.Write(kopf)
	zelle := func(s string) string {
		// Schutz vor Formeln in Tabellenprogrammen
		if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
			return "'" + s
		}
		return s
	}
	ordner := filepath.Join("Dateien", strings.TrimSuffix(filepath.Base(u.pfad), ".json"))
	for i, r := range u.sortiert() {
		z := []string{fmt.Sprint(i + 1), time.UnixMilli(int64(r.e.Zuletzt * 1000)).Format("02.01.2006 15:04")}
		if u.Bogen.quiz() {
			z = append(z, zelle(r.e.Name), fmt.Sprint(u.punkte(r.e)))
		}
		for _, f := range fr {
			v := r.e.A[f.ID]
			switch f.Typ {
			case "fragerunde":
				continue
			case "matrix":
				m := zahlen(v)
				for _, zl := range f.Zeilen {
					s := ""
					if x, ok := m[zl]; ok {
						s = fmt.Sprint(x)
					}
					z = append(z, s)
				}
				continue
			}
			s := ""
			switch {
			case v == nil:
			case f.Typ == "mehrfach" || f.Typ == "woerter":
				s = strings.Join(liste(v), " | ")
			case f.Typ == "rangfolge":
				var teile []string
				for j, o := range liste(v) {
					teile = append(teile, fmt.Sprintf("%d. %s", j+1, o))
				}
				s = strings.Join(teile, " | ")
			case f.Typ == "punkte":
				m := zahlen(v)
				var teile []string
				for _, o := range f.Optionen {
					if m[o] > 0 {
						teile = append(teile, fmt.Sprintf("%s: %d", o, m[o]))
					}
				}
				s = strings.Join(teile, " | ")
			case f.Typ == "termin":
				s = terminText(f, v)
			case f.Typ == "datei":
				if d := u.daten.Dateien[fmt.Sprint(v)]; d != nil {
					s = filepath.Join(ordner, d.Datei)
				}
			default:
				if n, ok := zahl(v); ok {
					s = fmt.Sprint(n)
				} else {
					s, _ = v.(string)
				}
			}
			if (f.Typ == "text" || f.Typ == "datei") && s != "" && u.aus[r.g+":"+f.ID] {
				s = "[ausgeblendet] " + s
			}
			z = append(z, zelle(s))
		}
		_ = w.Write(z)
	}
	for _, f := range fr {
		if f.Typ != "fragerunde" {
			continue
		}
		_ = w.Write([]string{})
		_ = w.Write([]string{"Fragerunde: " + zelle(f.Frage), "Stimmen", "Gestellt"})
		for _, q := range sortiereRunde(u.daten.Fragerunde[f.ID]) {
			t := q.Text
			if u.aus["q:"+f.ID+":"+q.K] {
				t = "[ausgeblendet] " + t
			}
			_ = w.Write([]string{zelle(t), fmt.Sprint(len(q.Stimmen)), time.UnixMilli(int64(q.T * 1000)).Format("02.01.2006 15:04")})
		}
	}
	w.Flush()
	return buf.Bytes()
}

func (u *Umfrage) Anzahl() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.daten.Antworten)
}

func enthaelt(l []string, s string) bool { return index(l, s) >= 0 }

func index(l []string, s string) int {
	for i, x := range l {
		if x == s {
			return i
		}
	}
	return -1
}
