package main

import (
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"time"
)

// Unter Linux über den NetworkManager. Das Profil gilt nur bis zum Schließen
// („save no“) und fasst die gespeicherten WLANs nicht an.

const (
	hotspotWarnung = "Der Laptop verlässt dafür sein jetziges WLAN und hat dann meist kein Internet. Danach verbindet er sich von selbst wieder."
	hotspotProfil  = "dicite-hotspot"
)

func nmcli(args ...string) (string, error) {
	return ausfuehren(45*time.Second, []string{"LC_ALL=C"}, "nmcli", args...)
}

func hotspotOeffnen(port int) (ip, hinweis string, err error) {
	if _, err := exec.LookPath("nmcli"); err != nil {
		return "", "", errors.New("dicite! kann den Hotspot hier nicht selbst öffnen (NetworkManager fehlt). Bitte in den Systemeinstellungen einen Hotspot einschalten und dicite! neu starten.")
	}
	_, _ = nmcli("radio", "wifi", "on")
	geraet, err := wlanGeraet()
	if err != nil {
		return "", "", err
	}
	_, _ = nmcli("connection", "delete", "id", hotspotProfil) // Rest eines Absturzes
	if _, err := nmcli("connection", "add", "save", "no", "type", "wifi", "ifname", geraet, "con-name", hotspotProfil,
		"autoconnect", "no", "ssid", hotspotName, "802-11-wireless.mode", "ap", "802-11-wireless.band", "bg",
		"wifi-sec.key-mgmt", "wpa-psk", "wifi-sec.psk", hotspotPasswort, "wifi-sec.proto", "rsn",
		"wifi-sec.pairwise", "ccmp", "wifi-sec.group", "ccmp",
		"ipv4.method", "shared", "ipv6.method", "disabled"); err != nil {
		return "", "", fmt.Errorf("Der Hotspot ließ sich nicht einrichten: %w", err)
	}
	if _, err := nmcli("--wait", "30", "connection", "up", "id", hotspotProfil); err != nil {
		_ = hotspotSchliessen()
		return "", "", fmt.Errorf("Der Hotspot ließ sich nicht öffnen: %w", err)
	}
	for i := 0; i < 20 && ip == ""; i++ {
		if ifc, err := net.InterfaceByName(geraet); err == nil {
			addrs, _ := ifc.Addrs()
			ip = ersteIPv4(addrs)
		}
		if ip == "" {
			time.Sleep(250 * time.Millisecond)
		}
	}
	if ip == "" {
		_ = hotspotSchliessen()
		return "", "", errors.New("Der Hotspot hat keine Adresse bekommen. Bitte noch einmal versuchen.")
	}
	return ip, firewallFreigeben(geraet, port), nil
}

func hotspotSchliessen() error {
	if _, err := nmcli("connection", "delete", "id", hotspotProfil); err != nil {
		if namen, e := nmcli("-g", "NAME", "connection", "show"); e == nil && !strings.Contains("\n"+namen+"\n", "\n"+hotspotProfil+"\n") {
			return nil // schon von Hand beendet
		}
		return fmt.Errorf("Der Hotspot ließ sich nicht schließen: %w", err)
	}
	return nil
}

// wlanGeraet sucht einen WLAN-Adapter, der Hotspot kann – am liebsten einen
// unbenutzten, dann bleibt der Laptop im Internet.
func wlanGeraet() (string, error) {
	out, err := nmcli("-t", "-f", "DEVICE,TYPE,STATE", "device")
	if err != nil {
		return "", fmt.Errorf("Der NetworkManager antwortet nicht: %w", err)
	}
	gefunden, wlan := "", false
	for _, z := range strings.Split(out, "\n") {
		t := strings.SplitN(z, ":", 3)
		if len(t) < 3 || t[1] != "wifi" || t[2] == "unmanaged" {
			continue
		}
		wlan = true
		if ap, _ := nmcli("-g", "WIFI-PROPERTIES.AP", "device", "show", t[0]); ap != "yes" {
			continue
		}
		if t[2] == "disconnected" {
			return t[0], nil
		}
		if gefunden == "" {
			gefunden = t[0]
		}
	}
	switch {
	case gefunden != "":
		return gefunden, nil
	case wlan:
		return "", errors.New("Der WLAN-Adapter dieses Laptops kann keinen Hotspot öffnen. Bitte den Hotspot eines Handys nehmen.")
	}
	return "", errors.New("Kein WLAN-Adapter gefunden. Bitte den Hotspot eines Handys nehmen.")
}

// firewallFreigeben: Fedora & Co. lassen im Hotspot (Zone nm-shared) nur DHCP
// und DNS zum Laptop durch. Nur der Port von dicite! wird geöffnet, und nur auf
// Zeit. Das System fragt dafür nach dem Passwort.
func firewallFreigeben(geraet string, port int) string {
	if _, err := exec.LookPath("firewall-cmd"); err != nil {
		return ""
	}
	fw := func(frist time.Duration, args ...string) (string, error) {
		return ausfuehren(frist, []string{"LC_ALL=C"}, "firewall-cmd", args...)
	}
	zone, err := fw(20*time.Second, "--get-zone-of-interface="+geraet)
	if err != nil || zone != "nm-shared" {
		return "" // keine laufende Firewall oder eine vom Nutzer gewählte Zone
	}
	frei := fmt.Sprintf("--add-port=%d/tcp", port)
	if _, err := fw(20*time.Second, "--zone=nm-shared", fmt.Sprintf("--query-port=%d/tcp", port)); err == nil {
		return ""
	}
	if _, err := fw(2*time.Minute, "--zone=nm-shared", frei, "--timeout=12h"); err != nil {
		return "Die Firewall lässt die Handys noch nicht zu dicite! durch. Bitte im Terminal ausführen: sudo firewall-cmd --zone=nm-shared " + frei
	}
	return ""
}

func ohneKonsole(*exec.Cmd) {}
