// dicite! – anonymes Live-Feedback im lokalen Netz.
//
// Ein Programm ohne Voraussetzungen: Doppelklick startet einen kleinen Webserver,
// öffnet den Browser mit der Startseite, und alle Teilnehmenden antworten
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

//go:embed web
var webFS embed.FS

// version setzt build.sh beim Bauen (-X main.version=…).
var version = "dev"

type App struct {
	ordner              string // Datenordner
	wunschPort          int
	port                int // 0, solange dicite! noch nicht gestartet ist
	ip                  string
	mu                  sync.Mutex
	aktiv               *Umfrage
	eigene              map[string]bool // IP-Adressen dieses Rechners
	qrCache             map[string][]byte
	fenster, fensterGen int // offene Begrüßungsfenster
	hotspot             hotspotZustand
}

func main() {
	port := flag.Int("port", 8000, "gewünschter Port (der nächste freie wird genommen)")
	ordner := flag.String("daten", "", "Datenordner (Standard: Ordner „dicite“ im Benutzerordner)")
	ohneBrowser := flag.Bool("kein-browser", false, "ohne Fenster sofort starten (z. B. auf einem Server)")
	flag.BoolVar(&nichtsOeffnen, "nichts-oeffnen", false, "keine Fenster oder Browser öffnen (für Tests)")
	flag.Parse()

	if *ordner == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		*ordner = datenordner(home)
	}
	app := &App{ordner: *ordner, wunschPort: *port, eigene: eigeneIPs(), qrCache: map[string][]byte{}}
	if err := app.ordnerAnlegen(); err != nil {
		abbruch("Der Datenordner konnte nicht angelegt werden: " + err.Error())
	}

	app.beiAbbruchAufraeumen()

	if *ohneBrowser {
		if err := app.serverStarten(); err != nil {
			abbruch(err.Error())
		}
		fmt.Println("\n  Beenden: Strg+C")
		select {}
	}
	if !nichtsOeffnen {
		imMenueEintragen()
	}
	app.fensterBetrieb()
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
		_ = os.WriteFile(hinweis, []byte(liesmichFragen), 0o644)
	}
	return nil
}

const liesmichFragen = `Eigene Fragebögen für dicite!
==============================

Am einfachsten legst du Fragebögen auf der Startseite über
„Neuen Fragebogen erstellen“ an. Sie landen dann als .json-Datei in diesem Ordner.

Jede .json-Datei in diesem Ordner erscheint auf der Startseite als Fragebogen.
Wer die Dateien von Hand schreibt oder von anderen bekommt, legt sie einfach
hierher und lädt die Startseite im Browser neu. Ein kleines Beispiel:

{
  "name": "Kurzes Feedback",
  "titel": "Wie war's?",
  "fragen": [
    { "id": "gesamt", "typ": "skala", "frage": "Wie zufrieden bist du insgesamt?",
      "links": "gar nicht", "rechts": "sehr" },
    { "id": "tempo", "typ": "auswahl", "frage": "Das Tempo war …",
      "optionen": ["zu langsam", "genau richtig", "zu schnell"] },
    { "id": "wunsch", "typ": "text", "frage": "Was sollte sich ändern?" }
  ]
}

Fragetypen ("typ"):
  skala       Zahlen von "von" bis "bis" (Standard 1–5), mit Beschriftung "links"/"rechts".
              "umgekehrt": true, wenn kleiner besser ist (z. B. Noten 1–6).
  matrix      mehrere Aussagen ("zeilen") auf derselben Skala wie bei skala;
              "darstellung": "zielscheibe" zeigt sie auf der Folie als Zielscheibe
  auswahl     genau eine der "optionen"
  mehrfach    beliebig viele der "optionen"
  rangfolge   "optionen" in eine Reihenfolge bringen
  punkte      "summe" Punkte (Standard 100) auf die "optionen" verteilen
  nps         Weiterempfehlung 0–10
  text        freie Antwort
  woerter     bis zu "anzahl" kurze Wörter (Standard 3), auf der Folie als Wortwolke
  termin      Terminfindung: "termine": [{"datum": "2027-03-01", "von": "14:00",
              "bis": "15:30"}, …] gibt Termine vor (✓ / ? / ✗); ohne Vorgaben tragen
              alle ihre freien Zeiten ein und dicite! sucht Zeitfenster von "dauer"
              Minuten (Standard 60). "ganzeTage": true sucht nur Tage,
              "vorschlaege": true erlaubt eigene Zeiten zusätzlich zu den Vorgaben.
  datei       Datei hochladen (bis 10 MB)
  fragerunde  Fragen stellen und die der anderen unterstützen
  abschnitt   Zwischenüberschrift mit "id", "titel" und "text" (keine Frage)

"pflicht": true macht eine Frage zur Pflichtfrage.

Verzweigungen: Fragen vom Typ auswahl, mehrfach, skala und nps können "pfade"
haben. Jeder Pfad gilt für bestimmte "antworten" (auswahl, mehrfach) oder
"werte" (skala, nps) und hat eigene "fragen", die wiederum verzweigen können.
Danach geht es für alle gemeinsam weiter; "ende": true beendet den Fragebogen
nach dem Pfad. Beispiel:

    { "id": "teilnahme", "typ": "auswahl", "frage": "Warst du dabei?",
      "optionen": ["ja", "nein"],
      "pfade": [
        { "antworten": ["ja"],   "fragen": [ { "id": "note", "typ": "skala", "frage": "Wie war es?" } ] },
        { "antworten": ["nein"], "fragen": [ { "id": "grund", "typ": "text", "frage": "Warum nicht?" } ],
          "ende": true }
      ] }

Ein Quiz entsteht mit "art": "quiz" am Fragebogen; richtige Antworten stehen
bei auswahl und mehrfach in "richtig": ["…"].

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

var nichtsOeffnen bool

func browserOeffnen(url string) {
	if nichtsOeffnen {
		fmt.Println("  (würde öffnen: " + url + ")")
		return
	}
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

// datenordner ist „dicite“ im Benutzerordner. Ein älterer Ordner „Dicite“ wird
// umbenannt, damit keine Antworten verloren gehen.
func datenordner(home string) string {
	neu := filepath.Join(home, "dicite")
	eintraege, _ := os.ReadDir(home)
	hatAlt, hatNeu := false, false
	for _, e := range eintraege {
		hatAlt = hatAlt || e.Name() == "Dicite"
		hatNeu = hatNeu || e.Name() == "dicite"
	}
	if hatAlt && !hatNeu {
		if err := os.Rename(filepath.Join(home, "Dicite"), neu); err != nil {
			return filepath.Join(home, "Dicite")
		}
	}
	return neu
}
