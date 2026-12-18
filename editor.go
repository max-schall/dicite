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
// Ohne id (oder mit der id eines eingebauten Bogens) entsteht eine neue Datei.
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
	// Fragen ohne id bekommen eine; vorhandene ids bleiben, damit alte Antworten passen.
	vergeben := map[string]bool{}
	for _, f := range fb.Fragen {
		if f.ID != "" {
			vergeben[f.ID] = true
		}
	}
	for i := range fb.Fragen {
		f := &fb.Fragen[i]
		f.Frage = strings.TrimSpace(f.Frage)
		if f.Typ == "abschnitt" {
			f.ID = ""
			f.Titel = strings.TrimSpace(f.Titel)
			if f.Titel == "" {
				http.Error(w, fmt.Sprintf("Zwischenüberschrift %d braucht einen Titel.", i+1), http.StatusBadRequest)
				return
			}
			continue
		}
		if f.Frage == "" {
			http.Error(w, fmt.Sprintf("Frage %d hat keinen Text.", i+1), http.StatusBadRequest)
			return
		}
		if f.ID == "" {
			for f.ID == "" || vergeben[f.ID] {
				f.ID = "f" + zufall(6)
			}
			vergeben[f.ID] = true
		}
		if !idMuster.MatchString(f.ID) {
			http.Error(w, "Ungültige Fragen-id: "+f.ID, http.StatusBadRequest)
			return
		}
		var opts []string
		for _, o := range f.Optionen {
			if o = strings.TrimSpace(o); o != "" && !enthaelt(opts, o) {
				opts = append(opts, o)
			}
		}
		f.Optionen = opts
		if f.Typ != "skala" {
			f.Von, f.Bis, f.Umgekehrt, f.Links, f.Rechts = 0, 0, false, "", ""
		}
		if f.Typ != "auswahl" && f.Typ != "mehrfach" {
			f.Optionen = nil
		}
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

// POST /api/beenden – beendet Dicite! (für macOS ohne Terminalfenster wichtig).
func (a *App) beenden(w http.ResponseWriter, r *http.Request) {
	json200(w, map[string]any{"ok": true})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	fmt.Println("  Dicite! wurde über die Startseite beendet.")
	go func() { time.Sleep(300 * time.Millisecond); os.Exit(0) }()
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
