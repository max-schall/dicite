package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"rsc.io/qr"
)

func (a *App) routen() http.Handler {
	statisch, _ := fs.Sub(webFS, "web")
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(statisch)))

	// Leitung der Umfrage (nur auf diesem Rechner)
	mux.HandleFunc("GET /{$}", a.nurLehrkraft(seite("start.html")))
	mux.HandleFunc("GET /praesentation", a.nurLehrkraft(seite("praesentation.html")))
	mux.HandleFunc("GET /api/setup", a.nurLehrkraft(a.setup))
	mux.HandleFunc("POST /api/start", a.nurLehrkraft(a.starten))
	mux.HandleFunc("GET /api/config", a.nurLehrkraft(a.config))
	mux.HandleFunc("GET /api/live", a.nurLehrkraft(a.live))
	mux.HandleFunc("POST /api/ausblenden", a.nurLehrkraft(a.ausblenden))
	mux.HandleFunc("POST /api/freigeben", a.nurLehrkraft(a.freigeben))
	mux.HandleFunc("GET /api/datei/{token}", a.nurLehrkraft(a.dateiZeigen))
	mux.HandleFunc("GET /api/bogen/export", a.nurLehrkraft(a.bogenExport))
	mux.HandleFunc("GET /api/export.csv", a.nurLehrkraft(a.export))
	mux.HandleFunc("GET /qr.svg", a.nurLehrkraft(a.qrBild))
	mux.HandleFunc("GET /wlan.svg", a.nurLehrkraft(a.wlanBild))
	mux.HandleFunc("POST /api/hotspot/oeffnen", a.nurLehrkraft(a.hotspotStarten))
	mux.HandleFunc("POST /api/hotspot/schliessen", a.nurLehrkraft(a.hotspotBeenden))
	mux.HandleFunc("GET /editor", a.nurLehrkraft(seite("editor.html")))
	mux.HandleFunc("GET /api/bogen", a.nurLehrkraft(a.bogenLaden))
	mux.HandleFunc("POST /api/bogen", a.nurLehrkraft(a.bogenSpeichern))
	mux.HandleFunc("POST /api/bogen/loeschen", a.nurLehrkraft(a.bogenLoeschen))
	mux.HandleFunc("POST /api/kurs/loeschen", a.nurLehrkraft(a.kursLoeschen))
	mux.HandleFunc("POST /api/beenden", a.nurLehrkraft(a.beenden))
	mux.HandleFunc("GET /fenster", a.nurLehrkraft(seite("fenster.html")))
	mux.HandleFunc("GET /api/fenster/status", a.nurLehrkraft(a.fensterStatus))
	mux.HandleFunc("GET /api/fenster/live", a.nurLehrkraft(a.fensterLive))
	mux.HandleFunc("POST /api/fenster/starten", a.nurLehrkraft(a.fensterStarten))
	mux.HandleFunc("POST /api/fenster/startseite", a.nurLehrkraft(a.fensterStartseite))
	mux.HandleFunc("GET /api/ping", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("dicite")) })

	// Teilnehmende (Pfad mit Zufallscode)
	mux.HandleFunc("GET /{code}", a.schueler(formularSeite))
	mux.HandleFunc("GET /api/s/{code}/config", a.schueler(a.schuelerConfig))
	mux.HandleFunc("GET /api/s/{code}/eigene", a.schueler(a.eigeneAntworten))
	mux.HandleFunc("POST /api/s/{code}/antwort", a.schueler(a.antwort))
	mux.HandleFunc("GET /api/s/{code}/fragerunde", a.schueler(a.fragerundeLesen))
	mux.HandleFunc("POST /api/s/{code}/fragerunde", a.schueler(a.frageStellen))
	mux.HandleFunc("POST /api/s/{code}/stimme", a.schueler(a.abstimmen))
	mux.HandleFunc("POST /api/s/{code}/datei", a.schueler(a.dateiHochladen))

	return sicherheitsKoepfe(mux)
}

func sicherheitsKoepfe(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		h.ServeHTTP(w, r)
	})
}

// Leitung = Anfrage kommt von diesem Rechner, an eine Adresse dieses Rechners
// (Host-Prüfung gegen DNS-Rebinding). Schreibende Anfragen brauchen zusätzlich
// den Kopf „X-Dicite“, den fremde Webseiten nicht ohne Erlaubnis senden können.
func (a *App) istLehrkraft(r *http.Request) bool {
	a.mu.Lock()
	eigene := a.eigene // wird nur als Ganzes ersetzt (netzSetzen)
	a.mu.Unlock()
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !eigene[strings.TrimPrefix(ip, "::ffff:")] {
		return false
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	host = strings.Trim(host, "[]")
	if host != "localhost" && !eigene[host] {
		return false
	}
	if r.Method == http.MethodPost && r.Header.Get("X-Dicite") != "1" {
		return false
	}
	return true
}

func (a *App) nurLehrkraft(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.istLehrkraft(r) {
			nichtGefunden(w)
			return
		}
		h(w, r)
	}
}

var codeMuster = regexp.MustCompile(`^[a-z0-9]{5}$`)

func (a *App) schueler(h func(http.ResponseWriter, *http.Request, *Umfrage)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := strings.ToLower(r.PathValue("code"))
		a.mu.Lock()
		u := a.aktiv
		a.mu.Unlock()
		if !codeMuster.MatchString(code) || u == nil || u.Code != code {
			nichtGefunden(w)
			return
		}
		h(w, r, u)
	}
}

func nichtGefunden(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	b, _ := webFS.ReadFile("web/nicht-gefunden.html")
	w.Write(b)
}

// seite liefert eine eingebettete HTML-Datei aus.
func seite(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := webFS.ReadFile("web/" + name)
		if err != nil {
			http.Error(w, "Seite fehlt", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	}
}

func formularSeite(w http.ResponseWriter, r *http.Request, _ *Umfrage) { seite("formular.html")(w, r) }

func json200(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func lesen(r *http.Request, v any) bool {
	b, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	return err == nil && json.Unmarshal(b, v) == nil
}

func (a *App) formURL(u *Umfrage) string {
	ip, port := a.netzadresse()
	return fmt.Sprintf("http://%s:%d/%s", ip, port, u.Code)
}

// ---------- Leitung ----------

func (a *App) setup(w http.ResponseWriter, r *http.Request) {
	type bogenInfo struct {
		ID, Name string
		Fragen   int
		Eigen    bool
		Quiz     bool
	}
	boegen := []bogenInfo{}
	for _, fb := range a.frageboegen() {
		boegen = append(boegen, bogenInfo{fb.ID, fb.Name, len(fb.echteFragen()), strings.HasPrefix(fb.ID, "eigen-"), fb.quiz()})
	}
	a.mu.Lock()
	var aktiv any
	if a.aktiv != nil {
		aktiv = map[string]any{"kurs": a.aktiv.Kurs, "fragebogen": a.aktiv.Bogen.ID}
	}
	a.mu.Unlock()
	ip, port := a.netzadresse()
	json200(w, map[string]any{
		"frageboegen": boegen, "kurse": a.kurse(), "aktiv": aktiv,
		"ordner": a.ordner, "netz": ip != "127.0.0.1", "adresse": fmt.Sprintf("%s:%d", ip, port), "hotspot": a.hotspotInfo(),
		"version": version,
	})
}

func (a *App) starten(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kurs       string `json:"kurs"`
		Fragebogen string `json:"fragebogen"`
		Neu        bool   `json:"neu"`
	}
	if !lesen(r, &req) {
		http.Error(w, "Ungültige Anfrage", http.StatusBadRequest)
		return
	}
	req.Kurs = strings.TrimSpace(req.Kurs)
	if req.Kurs == "" || len([]rune(req.Kurs)) > 80 {
		http.Error(w, "Bitte einen Namen für die Gruppe eingeben (höchstens 80 Zeichen).", http.StatusBadRequest)
		return
	}
	fb := a.bogen(req.Fragebogen)
	if fb == nil {
		http.Error(w, "Diesen Fragebogen gibt es nicht.", http.StatusBadRequest)
		return
	}
	pfad := a.datenPfad(req.Kurs, fb.ID)
	if req.Neu {
		if _, err := os.Stat(pfad); err == nil {
			archiv := strings.TrimSuffix(pfad, ".json") + "--archiv-" + time.Now().Format("2006-01-02-150405") + ".json.bak"
			if err := os.Rename(pfad, archiv); err != nil {
				http.Error(w, "Archivieren fehlgeschlagen: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
	}
	u, err := neueUmfrage(req.Kurs, fb, pfad, zufall(5))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	a.mu.Lock()
	alt := a.aktiv
	a.aktiv = u
	a.mu.Unlock()
	if alt != nil {
		close(alt.ende)
	}
	fmt.Printf("  Umfrage gestartet: %s · %s · %s\n", u.Kurs, fb.Name, a.formURL(u))
	json200(w, map[string]any{"ok": true})
}

func (a *App) aktuelle(w http.ResponseWriter) *Umfrage {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.aktiv == nil {
		http.Error(w, "Keine Umfrage aktiv", http.StatusConflict)
	}
	return a.aktiv
}

func (a *App) config(w http.ResponseWriter, r *http.Request) {
	u := a.aktuelle(w)
	if u == nil {
		return
	}
	url := a.formURL(u)
	json200(w, map[string]any{
		"kurs": u.Kurs, "titel": u.Bogen.Titel, "untertitel": u.Bogen.Untertitel, "folientext": u.Bogen.Folientext,
		"fragen": u.Bogen.Fragen, "art": u.Bogen.Art, "url": url, "anzeige": strings.TrimPrefix(url, "http://"), "code": u.Code,
		"hotspot": a.hotspotInfo(),
	})
}

func (a *App) live(w http.ResponseWriter, r *http.Request) {
	u := a.aktuelle(w)
	if u == nil {
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming nicht möglich", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	puls := time.NewTicker(15 * time.Second)
	defer puls.Stop()
	for {
		warte := u.warteKanal()
		b, _ := json.Marshal(u.Stand())
		fmt.Fprintf(w, "data: %s\n\n", b)
		fl.Flush()
	warten:
		for {
			select {
			case <-warte:
				break warten
			case <-u.ende:
				fmt.Fprint(w, "event: wechsel\ndata: {}\n\n")
				fl.Flush()
				return
			case <-puls.C:
				fmt.Fprint(w, ": puls\n\n")
				fl.Flush()
			case <-r.Context().Done():
				return
			}
		}
	}
}

func (a *App) ausblenden(w http.ResponseWriter, r *http.Request) {
	u := a.aktuelle(w)
	if u == nil {
		return
	}
	var req struct {
		K string `json:"k"`
	}
	if !lesen(r, &req) {
		http.Error(w, "Ungültige Anfrage", http.StatusBadRequest)
		return
	}
	json200(w, map[string]any{"ok": u.Umschalten(req.K)})
}

// POST /api/freigeben {f} – zeigt Antworten einer Frage auch vor der fünften Antwort (Doppelklick auf die Folie).
func (a *App) freigeben(w http.ResponseWriter, r *http.Request) {
	u := a.aktuelle(w)
	if u == nil {
		return
	}
	var req struct {
		F string `json:"f"`
	}
	if !lesen(r, &req) {
		http.Error(w, "Ungültige Anfrage", http.StatusBadRequest)
		return
	}
	frei, ok := u.Freigeben(req.F)
	json200(w, map[string]any{"ok": ok, "frei": frei})
}

var tokenMuster = regexp.MustCompile(`^[a-z0-9]{12}$`)

// GET /api/datei/{token} – hochgeladene Datei der laufenden Umfrage. Bilder werden
// direkt gezeigt, alles andere nur heruntergeladen (nie als Webseite geöffnet).
func (a *App) dateiZeigen(w http.ResponseWriter, r *http.Request) {
	u := a.aktuelle(w)
	if u == nil {
		return
	}
	token := r.PathValue("token")
	if !tokenMuster.MatchString(token) {
		http.NotFound(w, r)
		return
	}
	pfad, typ, ok := u.DateiPfad(token)
	if !ok {
		http.NotFound(w, r)
		return
	}
	b, err := os.ReadFile(pfad)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if istBild(typ) {
		w.Header().Set("Content-Type", typ)
	} else {
		if typ != "application/pdf" {
			typ = "application/octet-stream"
		}
		w.Header().Set("Content-Type", typ)
		w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(pfad)+`"`)
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'")
	w.Write(b)
}

// GET /api/bogen/export?id=… – Fragebogen als Datei zum Weitergeben.
func (a *App) bogenExport(w http.ResponseWriter, r *http.Request) {
	fb := a.bogen(r.URL.Query().Get("id"))
	if fb == nil {
		http.Error(w, "Fragebogen nicht gefunden", http.StatusNotFound)
		return
	}
	b, err := json.MarshalIndent(fb, "", "  ")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+kuerzel(fb.Name)+`.json"`)
	w.Write(append(b, '\n'))
}

func (a *App) export(w http.ResponseWriter, r *http.Request) {
	var u *Umfrage
	if kurs := r.URL.Query().Get("kurs"); kurs != "" {
		// Export eines früheren Kurses von der Startseite aus
		fb := a.bogen(r.URL.Query().Get("fragebogen"))
		if fb == nil {
			http.Error(w, "Fragebogen nicht gefunden", http.StatusNotFound)
			return
		}
		var err error
		if u, err = neueUmfrage(kurs, fb, a.datenPfad(kurs, fb.ID), ""); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	} else if u = a.aktuelle(w); u == nil {
		return
	}
	name := fmt.Sprintf("dicite-%s-%s.csv", kuerzel(u.Kurs), time.Now().Format("2006-01-02"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Write(u.CSV())
}

func (a *App) qrBild(w http.ResponseWriter, r *http.Request) {
	u := a.aktuelle(w)
	if u == nil {
		return
	}
	a.qrAusgeben(w, a.formURL(u))
}

func qrSVG(c *qr.Code) []byte {
	const rand = 3
	n := c.Size + 2*rand
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, n, n)
	fmt.Fprintf(&sb, `<rect width="%d" height="%d" fill="#FFFFFF"/><path fill="#1B2421" d="`, n, n)
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if c.Black(x, y) {
				fmt.Fprintf(&sb, "M%d %dh1v1h-1z", x+rand, y+rand)
			}
		}
	}
	sb.WriteString(`"/></svg>`)
	return []byte(sb.String())
}

// ---------- Teilnehmende ----------

func (a *App) schuelerConfig(w http.ResponseWriter, r *http.Request, u *Umfrage) {
	json200(w, map[string]any{"kurs": u.Kurs, "titel": u.Bogen.Titel, "untertitel": u.Bogen.Untertitel,
		"fragen": u.Bogen.fuerTeilnehmende(), "art": u.Bogen.Art, "minFreitext": minFreitext})
}

var geraetMuster = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

func (a *App) eigeneAntworten(w http.ResponseWriter, r *http.Request, u *Umfrage) {
	g := r.Header.Get("X-Geraet")
	if !geraetMuster.MatchString(g) {
		json200(w, map[string]any{"antworten": nil})
		return
	}
	antworten, name := u.Eigene(g)
	json200(w, map[string]any{"antworten": antworten, "name": name})
}

func (a *App) antwort(w http.ResponseWriter, r *http.Request, u *Umfrage) {
	var req struct {
		Geraet    string                     `json:"geraet"`
		Name      string                     `json:"name"`
		Antworten map[string]json.RawMessage `json:"antworten"`
	}
	if !lesen(r, &req) || !geraetMuster.MatchString(req.Geraet) {
		http.Error(w, "Ungültige Anfrage", http.StatusBadRequest)
		return
	}
	if err := u.Abgeben(req.Geraet, req.Name, req.Antworten); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	json200(w, map[string]any{"ok": true})
}

func (a *App) fragerundeLesen(w http.ResponseWriter, r *http.Request, u *Umfrage) {
	d, ok := u.Fragerunde(r.Header.Get("X-Geraet"), r.URL.Query().Get("f"))
	if !ok {
		http.Error(w, "Diese Fragerunde gibt es nicht.", http.StatusNotFound)
		return
	}
	json200(w, d)
}

func (a *App) frageStellen(w http.ResponseWriter, r *http.Request, u *Umfrage) {
	var req struct {
		Geraet string `json:"geraet"`
		F      string `json:"f"`
		Text   string `json:"text"`
	}
	if !lesen(r, &req) || !geraetMuster.MatchString(req.Geraet) {
		http.Error(w, "Ungültige Anfrage", http.StatusBadRequest)
		return
	}
	if err := u.FrageStellen(req.Geraet, req.F, req.Text); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	json200(w, map[string]any{"ok": true})
}

func (a *App) abstimmen(w http.ResponseWriter, r *http.Request, u *Umfrage) {
	var req struct {
		Geraet string `json:"geraet"`
		F      string `json:"f"`
		K      string `json:"k"`
	}
	if !lesen(r, &req) || !geraetMuster.MatchString(req.Geraet) {
		http.Error(w, "Ungültige Anfrage", http.StatusBadRequest)
		return
	}
	json200(w, map[string]any{"ok": u.Abstimmen(req.Geraet, req.F, req.K)})
}

// POST /api/s/{code}/datei?f=…&endung=… – Rohdaten der Datei im Rumpf, Gerät im Kopf X-Geraet.
func (a *App) dateiHochladen(w http.ResponseWriter, r *http.Request, u *Umfrage) {
	g := r.Header.Get("X-Geraet")
	if !geraetMuster.MatchString(g) {
		http.Error(w, "Ungültige Anfrage", http.StatusBadRequest)
		return
	}
	token, err := u.DateiSpeichern(g, r.URL.Query().Get("f"), r.URL.Query().Get("endung"), http.MaxBytesReader(w, r.Body, maxDatei+1))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	json200(w, map[string]any{"token": token})
}
