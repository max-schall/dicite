package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"rsc.io/qr"
)

// Der eigene Hotspot: Gibt es kein gemeinsames WLAN, öffnet der Laptop selbst
// eines. Name und Passwort sind fest, damit Handys es beim nächsten Mal
// wiedererkennen; das Passwort steht ohnehin für alle auf der Folie.
// Wie der Hotspot aufgeht, steht je Betriebssystem in hotspot_*.go:
//
//	hotspotOeffnen(port)  – öffnet ihn und liefert die IP-Adresse des Laptops darin
//	                        und ggf. einen Hinweis, was noch zu tun ist
//	hotspotSchliessen()   – stellt den Zustand von vorher wieder her
//	hotspotWarnung        – was beim Öffnen passiert (steht vor dem Öffnen auf der Folie)
const (
	hotspotName     = "dicite"
	hotspotPasswort = "dicite123" // WPA2 verlangt mindestens acht Zeichen
)

type hotspotZustand struct {
	schalten sync.Mutex // nur ein Öffnen/Schließen zur selben Zeit
	an       bool       // geschützt durch App.mu
	ipVorher string     // geschützt durch App.mu
}

func (a *App) netzadresse() (ip string, port int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ip, a.port
}

// netzSetzen übernimmt eine neue Adresse, sobald sich das Netz geändert hat.
// Auch die eigenen Adressen werden neu gelesen: Eine alte könnte inzwischen
// einem Handy gehören, das sonst als Leitung gelten würde.
func (a *App) netzSetzen(ip string, hotspot bool) {
	eigene := eigeneIPs()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ip, a.eigene, a.hotspot.an = ip, eigene, hotspot
}

func (a *App) hotspotInfo() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	return map[string]any{"an": a.hotspot.an, "name": hotspotName, "passwort": hotspotPasswort, "warnung": hotspotWarnung}
}

// POST /api/hotspot/oeffnen
func (a *App) hotspotStarten(w http.ResponseWriter, r *http.Request) {
	a.hotspot.schalten.Lock()
	defer a.hotspot.schalten.Unlock()
	a.mu.Lock()
	an, vorher, port := a.hotspot.an, a.ip, a.port
	a.mu.Unlock()
	hinweis := ""
	if !an {
		ip, h, err := hotspotOeffnen(port)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		hinweis = h
		a.netzSetzen(ip, true)
		a.mu.Lock()
		a.hotspot.ipVorher = vorher
		a.mu.Unlock()
		fmt.Printf("  Hotspot „%s“ ist offen, Adresse im Netz: http://%s:%d\n", hotspotName, ip, port)
	}
	json200(w, map[string]any{"ok": true, "hinweis": hinweis})
}

// POST /api/hotspot/schliessen
func (a *App) hotspotBeenden(w http.ResponseWriter, r *http.Request) {
	a.hotspot.schalten.Lock()
	defer a.hotspot.schalten.Unlock()
	a.mu.Lock()
	an, vorher := a.hotspot.an, a.hotspot.ipVorher
	a.mu.Unlock()
	if an {
		if err := hotspotSchliessen(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		// Der Laptop braucht einen Moment, bis er wieder im alten WLAN ist.
		if vorher != "127.0.0.1" {
			for i := 0; i < 30 && !eigeneIPs()[vorher]; i++ {
				time.Sleep(500 * time.Millisecond)
			}
		}
		ip := lanIP()
		if eigeneIPs()[vorher] {
			ip = vorher
		}
		a.netzSetzen(ip, false)
		fmt.Println("  Hotspot geschlossen, Adresse im Netz: " + ip)
	}
	json200(w, map[string]any{"ok": true})
}

// programmEnde schließt den Hotspot, bevor dicite! endet.
func (a *App) programmEnde() {
	a.hotspot.schalten.Lock() // wartet ein laufendes Öffnen ab; bleibt bis zum Ende gesperrt
	a.mu.Lock()
	an := a.hotspot.an
	a.mu.Unlock()
	if an {
		if err := hotspotSchliessen(); err != nil {
			fmt.Println("  " + err.Error())
		}
	}
	os.Exit(0)
}

// beiAbbruchAufraeumen beendet dicite! auch bei Strg+C ordentlich.
func (a *App) beiAbbruchAufraeumen() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-c
		signal.Stop(c) // ein zweites Strg+C bricht sofort ab
		a.programmEnde()
	}()
}

// GET /wlan.svg – QR-Code, mit dem Handys dem Hotspot beitreten.
func (a *App) wlanBild(w http.ResponseWriter, r *http.Request) {
	a.qrAusgeben(w, "WIFI:T:WPA;S:"+hotspotName+";P:"+hotspotPasswort+";;")
}

func (a *App) qrAusgeben(w http.ResponseWriter, inhalt string) {
	a.mu.Lock()
	svg, ok := a.qrCache[inhalt]
	a.mu.Unlock()
	if !ok {
		c, err := qr.Encode(inhalt, qr.M)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		svg = qrSVG(c)
		a.mu.Lock()
		a.qrCache[inhalt] = svg
		a.mu.Unlock()
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Write(svg)
}

// ---------- Hilfen für hotspot_*.go ----------

// ausfuehren startet ein Systemprogramm und liefert dessen Ausgabe; schlägt es
// fehl, steht seine Meldung im Fehler.
func ausfuehren(frist time.Duration, umgebung []string, name string, args ...string) (string, error) {
	ctx, stopp := context.WithTimeout(context.Background(), frist)
	defer stopp()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), umgebung...)
	ohneKonsole(cmd)
	var fehler strings.Builder
	cmd.Stderr = &fehler
	out, err := cmd.Output()
	text := strings.TrimSpace(string(out))
	if err != nil {
		if ctx.Err() != nil {
			return text, errors.New("Zeit abgelaufen")
		}
		if m := strings.TrimSpace(fehler.String()); m != "" {
			return text, errors.New(m)
		}
		return text, err
	}
	return text, nil
}

func ersteIPv4(addrs []net.Addr) string {
	for _, ad := range addrs {
		if n, ok := ad.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
			return n.IP.String()
		}
	}
	return ""
}
