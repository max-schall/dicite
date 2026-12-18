// Dicite! – anonymes Unterrichtsfeedback im lokalen Netz.
//
// Ein Programm ohne Voraussetzungen: Doppelklick startet einen kleinen Webserver,
// öffnet den Browser mit der Startseite, und Schülerinnen und Schüler antworten
// per QR-Code mit dem Handy.
package main

import (
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

var version = "dev"

//go:embed web
var webFS embed.FS

//go:embed fragen/*.json
var fragenFS embed.FS

type App struct {
	ordner  string // Datenordner der Lehrkraft
	port    int
	ip      string
	mu      sync.Mutex
	aktiv   *Umfrage
	eigene  map[string]bool // IP-Adressen dieses Rechners
	qrCache map[string][]byte
}

func main() {
	port := flag.Int("port", 8000, "gewünschter Port (der nächste freie wird genommen)")
	ordner := flag.String("daten", "", "Datenordner (Standard: Ordner „Dicite“ im Benutzerordner)")
	ohneBrowser := flag.Bool("kein-browser", false, "Browser nicht automatisch öffnen")
	flag.Parse()

	if *ordner == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		*ordner = filepath.Join(home, "Dicite")
	}
	app := &App{ordner: *ordner, eigene: eigeneIPs(), qrCache: map[string][]byte{}}
	if err := app.ordnerAnlegen(); err != nil {
		abbruch("Der Datenordner konnte nicht angelegt werden: " + err.Error())
	}

	// Läuft Dicite! schon? Dann nur die Startseite öffnen statt ein zweites Mal zu starten.
	if laeuftSchon(*port) {
		url := fmt.Sprintf("http://localhost:%d/", *port)
		fmt.Println("\n  Dicite! läuft bereits – die Startseite wird geöffnet: " + url)
		if !*ohneBrowser {
			browserOeffnen(url)
		}
		time.Sleep(2 * time.Second)
		return
	}

	ln, p, err := lauschen(*port)
	if err != nil {
		abbruch("Kein freier Port gefunden: " + err.Error())
	}
	app.port = p
	app.ip = lanIP()

	start := fmt.Sprintf("http://localhost:%d/", p)
	fmt.Println()
	fmt.Println("  Dicite! " + version + " läuft.")
	fmt.Println()
	fmt.Println("  Startseite (nur auf diesem Rechner):  " + start)
	fmt.Printf("  Adresse im Netz:                       http://%s:%d\n", app.ip, p)
	fmt.Println("  Daten:                                 " + app.ordner)
	if app.ip == "127.0.0.1" {
		fmt.Println("\n  Achtung: Kein Netzwerk gefunden – Handys können sich nicht verbinden.")
	}
	fmt.Println("\n  Dieses Fenster offen lassen. Beenden: Fenster schließen, Strg+C")
	fmt.Println("  oder auf der Startseite „Dicite! beenden“.")
	fmt.Println()

	if !*ohneBrowser {
		go func() { time.Sleep(400 * time.Millisecond); browserOeffnen(start) }()
	}
	srv := &http.Server{Handler: app.routen(), ReadHeaderTimeout: 10 * time.Second}
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		abbruch(err.Error())
	}
}

func abbruch(msg string) {
	fmt.Println("\n  Fehler: " + msg)
	fmt.Println("\n  Enter drücken zum Schließen …")
	fmt.Scanln()
	os.Exit(1)
}

func (a *App) ordnerAnlegen() error {
	for _, d := range []string{"Antworten", "Fragen"} {
		if err := os.MkdirAll(filepath.Join(a.ordner, d), 0o755); err != nil {
			return err
		}
	}
	hinweis := filepath.Join(a.ordner, "Fragen", "LIESMICH.txt")
	if _, err := os.Stat(hinweis); errors.Is(err, fs.ErrNotExist) {
		beispiel, _ := fragenFS.ReadFile("fragen/kurzfeedback.json")
		_ = os.WriteFile(filepath.Join(a.ordner, "Fragen", "Beispiel.json.txt"), beispiel, 0o644)
		_ = os.WriteFile(hinweis, []byte(liesmichFragen), 0o644)
	}
	return nil
}

const liesmichFragen = `Eigene Fragebögen für Dicite!
==============================

Jede .json-Datei in diesem Ordner erscheint auf der Startseite als Fragebogen.
Als Vorlage dient "Beispiel.json.txt": kopieren, in z. B. "Mathe.json" umbenennen,
Fragen anpassen, Dicite! neu laden (Startseite im Browser aktualisieren).

Fragetypen ("typ"):
  skala      Zahlen von "von" bis "bis" (Standard 1–5), mit Beschriftung "links"/"rechts".
             "umgekehrt": true, wenn kleiner besser ist (z. B. Schulnoten 1–6).
  auswahl    genau eine der "optionen"
  mehrfach   beliebig viele der "optionen"
  text       freie Antwort
  abschnitt  Zwischenüberschrift mit "titel" und "text" (keine Frage)

Jede Frage braucht eine eigene "id" (nur Buchstaben, Ziffern, _ oder -).
`

// ---------- Fragebögen und Kurse ----------

func (a *App) frageboegen() []*Fragebogen {
	var out []*Fragebogen
	laden := func(id string, b []byte) {
		var fb Fragebogen
		if err := json.Unmarshal(b, &fb); err != nil {
			fmt.Printf("  Fragebogen %s übersprungen: %v\n", id, err)
			return
		}
		if err := fb.pruefen(); err != nil {
			fmt.Printf("  Fragebogen %s übersprungen: %v\n", id, err)
			return
		}
		fb.ID = id
		out = append(out, &fb)
	}
	eingebaut, _ := fs.Glob(fragenFS, "fragen/*.json")
	for _, p := range eingebaut {
		b, _ := fragenFS.ReadFile(p)
		laden(strings.TrimSuffix(filepath.Base(p), ".json"), b)
	}
	eigene, _ := filepath.Glob(filepath.Join(a.ordner, "Fragen", "*.json"))
	for _, p := range eigene {
		b, err := os.ReadFile(p)
		if err == nil {
			laden("eigen-"+kuerzel(strings.TrimSuffix(filepath.Base(p), ".json")), b)
		}
	}
	return out
}

func (a *App) bogen(id string) *Fragebogen {
	for _, fb := range a.frageboegen() {
		if fb.ID == id {
			return fb
		}
	}
	return nil
}

var nichtErlaubt = regexp.MustCompile(`[^a-z0-9]+`)

func kuerzel(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(s)
	s = strings.Trim(nichtErlaubt.ReplaceAllString(s, "-"), "-")
	if s == "" {
		s = "kurs"
	}
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

func (a *App) datenPfad(kurs, bogenID string) string {
	return filepath.Join(a.ordner, "Antworten", kuerzel(kurs)+"--"+bogenID+".json")
}

type kursInfo struct {
	Kurs       string `json:"kurs"`
	Fragebogen string `json:"fragebogen"`
	BogenName  string `json:"bogenName"`
	Antworten  int    `json:"antworten"`
	Zuletzt    string `json:"zuletzt"`
	sort       time.Time
}

func (a *App) kurse() []kursInfo {
	namen := map[string]string{}
	for _, fb := range a.frageboegen() {
		namen[fb.ID] = fb.Name
	}
	dateien, _ := filepath.Glob(filepath.Join(a.ordner, "Antworten", "*.json"))
	out := []kursInfo{}
	for _, p := range dateien {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var d datei
		if json.Unmarshal(b, &d) != nil || d.Kurs == "" {
			continue
		}
		st, _ := os.Stat(p)
		out = append(out, kursInfo{Kurs: d.Kurs, Fragebogen: d.Fragebogen, BogenName: namen[d.Fragebogen],
			Antworten: len(d.Antworten), Zuletzt: st.ModTime().Format("02.01.2006, 15:04"), sort: st.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].sort.After(out[j].sort) })
	return out
}

// ---------- Netzwerk ----------

func lauschen(wunsch int) (net.Listener, int, error) {
	var letzter error
	for p := wunsch; p < wunsch+20; p++ {
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", p))
		if err == nil {
			return ln, p, nil
		}
		letzter = err
	}
	return nil, 0, letzter
}

func laeuftSchon(port int) bool {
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

// IP-Adresse im lokalen Netz (es wird nichts gesendet).
func lanIP() string {
	c, err := net.Dial("udp", "10.255.255.255:1")
	if err == nil {
		defer c.Close()
		if a, ok := c.LocalAddr().(*net.UDPAddr); ok && !a.IP.IsLoopback() {
			return a.IP.String()
		}
	}
	addrs, _ := net.InterfaceAddrs()
	for _, ad := range addrs {
		if n, ok := ad.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && n.IP.IsPrivate() {
			return n.IP.String()
		}
	}
	return "127.0.0.1"
}

func eigeneIPs() map[string]bool {
	m := map[string]bool{"127.0.0.1": true, "::1": true}
	addrs, _ := net.InterfaceAddrs()
	for _, ad := range addrs {
		if n, ok := ad.(*net.IPNet); ok {
			m[n.IP.String()] = true
		}
	}
	return m
}

func browserOeffnen(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		fmt.Println("  Browser konnte nicht geöffnet werden. Bitte diese Adresse öffnen: " + url)
	}
}

// Zufallscode ohne verwechselbare Zeichen (kein l/1, o/0).
func zufall(n int) string {
	const z = "abcdefghjkmnpqrstuvwxyz23456789"
	b := make([]byte, n)
	for i := range b {
		k, _ := rand.Int(rand.Reader, big.NewInt(int64(len(z))))
		b[i] = z[k.Int64()]
	}
	return string(b)
}
