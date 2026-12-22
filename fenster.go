package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// Das Begrüßungsfenster: Beim Doppelklick öffnet sich ein kleines Fenster
// (Edge/Chrome im App-Modus, sonst ein Browser-Tab). Erst „dicite! starten“
// öffnet dicite! für die Handys. Wird das Fenster geschlossen, endet dicite!.

// Feste Adresse des Fensters, damit ein zweiter Start das laufende dicite! findet.
const fensterPort = 47613

// fensterBetrieb läuft bis zum Programmende.
func (a *App) fensterBetrieb() {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", fensterPort))
	if err != nil {
		if pingt(fensterPort) {
			// dicite! läuft schon: nur dessen Fenster wieder öffnen.
			fensterOeffnen(fmt.Sprintf("http://127.0.0.1:%d/fenster", fensterPort), a.ordner)
			time.Sleep(time.Second)
			return
		}
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			abbruch("dicite! konnte nicht starten: " + err.Error())
		}
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/fenster", ln.Addr().(*net.TCPAddr).Port)
	fmt.Println("\n  dicite! – Begrüßungsfenster: " + url)
	fmt.Println("  Wird das Fenster geschlossen, endet dicite!.")
	go fensterOeffnen(url, a.ordner)
	srv := &http.Server{Handler: a.routen(), ReadHeaderTimeout: 10 * time.Second}
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		abbruch(err.Error())
	}
}

func pingt(port int) bool {
	c := http.Client{Timeout: 700 * time.Millisecond}
	r, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/ping", port))
	if err != nil {
		return false
	}
	defer r.Body.Close()
	b := make([]byte, 16)
	n, _ := r.Body.Read(b)
	return string(b[:n]) == "dicite"
}

// serverStarten öffnet dicite! im Netz (für Handys und die Startseite).
func (a *App) serverStarten() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.port != 0 {
		return nil
	}
	ln, p, err := lauschen(a.wunschPort)
	if err != nil {
		return fmt.Errorf("kein freier Port: %w", err)
	}
	a.port, a.ip = p, lanIP()
	srv := &http.Server{Handler: a.routen(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Println("  Fehler: " + err.Error())
		}
	}()
	fmt.Println()
	fmt.Println("  dicite! läuft.")
	fmt.Printf("  Startseite (nur auf diesem Rechner):  http://localhost:%d/\n", p)
	fmt.Printf("  Adresse im Netz:                       http://%s:%d\n", a.ip, p)
	fmt.Println("  Daten:                                 " + a.ordner)
	if a.ip == "127.0.0.1" {
		fmt.Println("\n  Achtung: Kein Netzwerk gefunden – Handys können sich nicht verbinden.")
	}
	return nil
}

func (a *App) startseite() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.port == 0 {
		return ""
	}
	return fmt.Sprintf("http://localhost:%d/", a.port)
}

// ---------- Schnittstelle für das Fenster ----------

func (a *App) fensterStatus(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	port, ip := a.port, a.ip
	a.mu.Unlock()
	json200(w, map[string]any{
		"laeuft":  port != 0,
		"start":   a.startseite(),
		"adresse": fmt.Sprintf("%s:%d", ip, port),
		"netz":    ip != "127.0.0.1",
		"ordner":  a.ordner,
		"version": version,
	})
}

func (a *App) fensterStarten(w http.ResponseWriter, r *http.Request) {
	if err := a.serverStarten(); err != nil {
		http.Error(w, "dicite! konnte nicht starten: "+err.Error(), http.StatusInternalServerError)
		return
	}
	go browserOeffnen(a.startseite())
	a.fensterStatus(w, r)
}

func (a *App) fensterStartseite(w http.ResponseWriter, r *http.Request) {
	if s := a.startseite(); s != "" {
		go browserOeffnen(s)
	}
	json200(w, map[string]any{"ok": true})
}

// fensterLive hält die Verbindung zum Fenster. Ist kein Fenster mehr offen
// (auch nicht nach kurzem Warten, z. B. beim Neuladen), endet dicite!.
func (a *App) fensterLive(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "kein Streaming", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	a.mu.Lock()
	a.fenster++
	a.fensterGen++
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.fenster--
		a.fensterGen++
		n, gen := a.fenster, a.fensterGen
		a.mu.Unlock()
		if n == 0 {
			go func() {
				time.Sleep(5 * time.Second)
				a.mu.Lock()
				still := a.fenster == 0 && a.fensterGen == gen
				a.mu.Unlock()
				if still {
					fmt.Println("  Fenster geschlossen – dicite! wird beendet.")
					a.programmEnde()
				}
			}()
		}
	}()
	fmt.Fprint(w, "event: hallo\ndata: 1\n\n")
	fl.Flush()
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-t.C:
			fmt.Fprint(w, ": da\n\n")
			fl.Flush()
		}
	}
}

// ---------- Fenster öffnen ----------

// fensterOeffnen nimmt Edge oder Chrome im App-Modus (ein schlichtes Fenster
// ohne Adressleiste); gibt es keinen, öffnet sich ein normaler Browser-Tab.
func fensterOeffnen(url, ordner string) {
	if nichtsOeffnen {
		fmt.Println("  (würde Fenster öffnen: " + url + ")")
		return
	}
	profil := filepath.Join(os.TempDir(), "dicite-fenster")
	if d, err := os.UserCacheDir(); err == nil {
		profil = filepath.Join(d, "dicite", "Fenster")
	}
	for _, b := range chromiumKandidaten() {
		cmd := exec.Command(b, "--app="+url, "--user-data-dir="+profil, "--window-size=480,660",
			"--no-first-run", "--no-default-browser-check", "--disable-features=Translate",
			"--class=dicite") // Linux: Fenster gehört zum Menüeintrag dicite.desktop
		if cmd.Start() == nil {
			go cmd.Wait()
			return
		}
	}
	browserOeffnen(url)
}

func chromiumKandidaten() []string {
	var liste []string
	gibts := func(p string) {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			liste = append(liste, p)
		}
	}
	switch runtime.GOOS {
	case "windows":
		for _, basis := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
			if basis != "" {
				gibts(filepath.Join(basis, `Microsoft\Edge\Application\msedge.exe`))
				gibts(filepath.Join(basis, `Google\Chrome\Application\chrome.exe`))
			}
		}
	case "darwin":
		home, _ := os.UserHomeDir()
		for _, app := range []string{"Google Chrome.app/Contents/MacOS/Google Chrome", "Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"Chromium.app/Contents/MacOS/Chromium", "Brave Browser.app/Contents/MacOS/Brave Browser"} {
			gibts("/Applications/" + app)
			gibts(filepath.Join(home, "Applications", app))
		}
	default:
		for _, n := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"} {
			if p, err := exec.LookPath(n); err == nil {
				liste = append(liste, p)
			}
		}
	}
	return liste
}
