package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Eigene Fragebögen liegen als JSON-Dateien im Ordner „Fragen“ im Datenordner.

func (a *App) eigeneDatei(id string) string {
	dateien, _ := filepath.Glob(filepath.Join(a.ordner, "Fragen", "*.json"))
	for _, p := range dateien {
		if "eigen-"+kuerzel(strings.TrimSuffix(filepath.Base(p), ".json")) == id {
			return p
		}
	}
	return ""
}

// GET /api/bogen?id=… – ein Fragebogen vollständig (für den Editor).
func (a *App) bogenLaden(w http.ResponseWriter, r *http.Request) {
	fb := a.bogen(r.URL.Query().Get("id"))
	if fb == nil {
		http.Error(w, "Fragebogen nicht gefunden", http.StatusNotFound)
		return
	}
	json200(w, map[string]any{"id": fb.ID, "eigen": strings.HasPrefix(fb.ID, "eigen-"), "bogen": fb})
}

var idMuster = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// POST /api/bogen {id, bogen} – speichert einen eigenen Fragebogen.
// Ohne id entsteht eine neue Datei.
func (a *App) bogenSpeichern(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID    string     `json:"id"`
		Bogen Fragebogen `json:"bogen"`
	}
	if !lesen(r, &req) {
		http.Error(w, "Ungültige Anfrage", http.StatusBadRequest)
		return
	}
	fb := req.Bogen
	fb.Name = strings.TrimSpace(fb.Name)
	fb.Titel = strings.TrimSpace(fb.Titel)
	if fb.Name == "" {
		http.Error(w, "Bitte dem Fragebogen einen Namen geben.", http.StatusBadRequest)
		return
	}
	if fb.Titel == "" {
		fb.Titel = fb.Name
	}
	if fb.Art != "quiz" {
		fb.Art = ""
	}
	// Fragen ohne id bekommen eine; vorhandene ids bleiben, damit alte Antworten passen.
	vergeben := map[string]bool{}
	for _, f := range alle(fb.Fragen) {
		if f.ID != "" {
			vergeben[f.ID] = true
		}
	}
	if err := bereinigen(fb.Fragen, fb.Art == "quiz", vergeben, ""); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := fb.pruefen(); err != nil {
		http.Error(w, "Fragebogen unvollständig: "+err.Error(), http.StatusBadRequest)
		return
	}

	pfad := ""
	if strings.HasPrefix(req.ID, "eigen-") {
		pfad = a.eigeneDatei(req.ID)
	}
	if pfad == "" {
		basis := kuerzel(fb.Name)
		pfad = filepath.Join(a.ordner, "Fragen", basis+".json")
		for n := 2; ; n++ {
			if _, err := os.Stat(pfad); errors.Is(err, fs.ErrNotExist) {
				break
			}
			pfad = filepath.Join(a.ordner, "Fragen", fmt.Sprintf("%s-%d.json", basis, n))
		}
	}
	b, err := json.MarshalIndent(fb, "", "  ")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := os.WriteFile(pfad, append(b, '\n'), 0o644); err != nil {
		http.Error(w, "Speichern fehlgeschlagen: "+err.Error(), http.StatusInternalServerError)
		return
	}
	json200(w, map[string]any{"ok": true, "id": "eigen-" + kuerzel(strings.TrimSuffix(filepath.Base(pfad), ".json"))})
}

// POST /api/bogen/loeschen {id} – benennt die Datei um (…json.geloescht), nichts geht verloren.
func (a *App) bogenLoeschen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !lesen(r, &req) {
		http.Error(w, "Ungültige Anfrage", http.StatusBadRequest)
		return
	}
	pfad := a.eigeneDatei(req.ID)
	if pfad == "" {
		http.Error(w, "Nur eigene Fragebögen können gelöscht werden.", http.StatusBadRequest)
		return
	}
	ziel := pfad + "." + time.Now().Format("2006-01-02-150405") + ".geloescht"
	if err := os.Rename(pfad, ziel); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json200(w, map[string]any{"ok": true})
}

// POST /api/beenden – beendet dicite! (für macOS ohne Terminalfenster wichtig).
func (a *App) beenden(w http.ResponseWriter, r *http.Request) {
	json200(w, map[string]any{"ok": true})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	fmt.Println("  dicite! wurde über die Startseite beendet.")
	go func() { time.Sleep(300 * time.Millisecond); a.programmEnde() }()
}

// POST /api/kurs/loeschen {kurs, fragebogen} – entfernt eine Gruppe aus der Liste.
// Die Datei wird nur umbenannt (…json.<Zeit>.geloescht) und lässt sich so notfalls zurückholen.
func (a *App) kursLoeschen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kurs       string `json:"kurs"`
		Fragebogen string `json:"fragebogen"`
	}
	if !lesen(r, &req) || strings.TrimSpace(req.Kurs) == "" || !idMuster.MatchString(strings.TrimPrefix(req.Fragebogen, "eigen-")) {
		http.Error(w, "Ungültige Anfrage", http.StatusBadRequest)
		return
	}
	pfad := a.datenPfad(req.Kurs, req.Fragebogen)
	if _, err := os.Stat(pfad); err != nil {
		http.Error(w, "Diese Gruppe gibt es nicht mehr.", http.StatusNotFound)
		return
	}
	// Läuft die Umfrage gerade, wird sie beendet.
	a.mu.Lock()
	var alt *Umfrage
	if a.aktiv != nil && a.aktiv.pfad == pfad {
		alt, a.aktiv = a.aktiv, nil
	}
	a.mu.Unlock()
	if alt != nil {
		close(alt.ende)
	}
	ziel := pfad + "." + time.Now().Format("2006-01-02-150405") + ".geloescht"
	if err := os.Rename(pfad, ziel); err != nil {
		http.Error(w, "Löschen fehlgeschlagen: "+err.Error(), http.StatusInternalServerError)
		return
	}
	fmt.Println("  Gruppe gelöscht: " + req.Kurs)
	json200(w, map[string]any{"ok": true})
}

func bereinigtListe(l []string) []string {
	var out []string
	for _, o := range l {
		if o = strings.TrimSpace(o); o != "" && !enthaelt(out, o) {
			out = append(out, o)
		}
	}
	return out
}

// bereinigen räumt eine Fragenliste (und ihre Verzweigungen) vor dem Speichern auf:
// Felder, die zur Frageart nicht passen, fallen weg; neue Fragen bekommen eine id.
func bereinigen(l []Frage, quiz bool, vergeben map[string]bool, wo string) error {
	neueID := func(f *Frage, vorn string) {
		for f.ID == "" || vergeben[f.ID] {
			f.ID = vorn + zufall(6)
		}
		vergeben[f.ID] = true
	}
	nr := 0
	for i := range l {
		f := &l[i]
		f.Frage = strings.TrimSpace(f.Frage)
		if f.Typ == "abschnitt" {
			f.Titel = strings.TrimSpace(f.Titel)
			if f.Titel == "" {
				return fmt.Errorf("Eine Zwischenüberschrift%s braucht einen Titel.", wo)
			}
			if f.ID == "" {
				neueID(f, "s")
			}
			if !idMuster.MatchString(f.ID) {
				return fmt.Errorf("Ungültige id: %s", f.ID)
			}
			*f = Frage{ID: f.ID, Typ: f.Typ, Titel: f.Titel, Text: f.Text}
			continue
		}
		nr++
		if f.Frage == "" {
			return fmt.Errorf("Frage %d%s hat keinen Text.", nr, wo)
		}
		if f.ID == "" {
			neueID(f, "f")
		}
		if !idMuster.MatchString(f.ID) {
			return fmt.Errorf("Ungültige Fragen-id: %s", f.ID)
		}
		f.Optionen = bereinigtListe(f.Optionen)
		f.Zeilen = bereinigtListe(f.Zeilen)
		f.Titel, f.Text = "", ""
		switch f.Typ {
		case "skala", "matrix":
		default:
			f.Von, f.Bis, f.Umgekehrt, f.Links, f.Rechts = 0, 0, false, "", ""
		}
		switch f.Typ {
		case "auswahl", "mehrfach", "rangfolge", "punkte":
		default:
			f.Optionen = nil
		}
		if f.Typ != "matrix" {
			f.Zeilen = nil
		}
		if f.Typ != "matrix" || f.Darstellung != "zielscheibe" {
			f.Darstellung = ""
		}
		if f.Typ != "woerter" {
			f.Anzahl = 0
		} else if f.Anzahl < 1 || f.Anzahl > 5 {
			f.Anzahl = 3
		}
		if f.Typ != "punkte" {
			f.Summe = 0
		} else if f.Summe < 1 || f.Summe > 1000 {
			f.Summe = 100
		}
		if f.Typ == "fragerunde" {
			f.Pflicht = false
		}
		if f.Typ == "termin" {
			var termine []Termin
			gesehen := map[string]bool{}
			for _, t := range f.Termine {
				if f.GanzeTage || t.Von == "" {
					t.Von, t.Bis = "", ""
				}
				if t.Datum == "" || gesehen[t.schluessel()] {
					continue
				}
				if t.Von != "" && t.Bis != "" && minuten(t.Von) >= minuten(t.Bis) {
					return fmt.Errorf("Frage „%s“: Beim Termin am %s endet die Zeit vor dem Anfang.", f.Frage, terminAnzeige(t.Datum, "", ""))
				}
				gesehen[t.schluessel()] = true
				termine = append(termine, t)
			}
			f.Termine = termine
			if f.GanzeTage {
				f.Dauer = 0
			} else if f.Dauer < 5 || f.Dauer > 24*60 {
				f.Dauer = 60
			}
			if len(f.Termine) == 0 {
				f.Vorschlaege = false
			}
		} else {
			f.Termine, f.Dauer, f.GanzeTage, f.Vorschlaege = nil, 0, false, false
		}
		var richtig []string
		if quiz && (f.Typ == "auswahl" || f.Typ == "mehrfach") {
			for _, o := range bereinigtListe(f.Richtig) {
				if enthaelt(f.Optionen, o) {
					richtig = append(richtig, o)
				}
			}
			if f.Typ == "auswahl" && len(richtig) > 1 {
				richtig = richtig[:1]
			}
		}
		f.Richtig = richtig
		// Verzweigungen: Bedingungen auf gültige Antworten beschränken, leere Zweige weg
		if !verzweigbar(f.Typ) {
			f.Pfade = nil
		}
		var pfade []Pfad
		for _, p := range f.Pfade {
			var ant []string
			var werte []int
			if f.Typ == "auswahl" || f.Typ == "mehrfach" {
				for _, o := range bereinigtListe(p.Antworten) {
					if enthaelt(f.Optionen, o) {
						ant = append(ant, o)
					}
				}
			} else {
				for _, x := range p.Werte {
					if x >= f.von() && x <= f.bis() && !slices.Contains(werte, x) {
						werte = append(werte, x)
					}
				}
				slices.Sort(werte)
			}
			if len(ant)+len(werte) == 0 {
				if len(p.Fragen) > 0 {
					return fmt.Errorf("Ein Zweig bei „%s“ gehört zu keiner Antwort. Bitte Antworten für den Zweig wählen.", f.Frage)
				}
				continue
			}
			p.Antworten, p.Werte = ant, werte
			if p.Fragen == nil {
				p.Fragen = []Frage{}
			}
			if err := bereinigen(p.Fragen, quiz, vergeben, " im Zweig von „"+f.Frage+"“"); err != nil {
				return err
			}
			pfade = append(pfade, p)
		}
		f.Pfade = pfade
	}
	return nil
}
