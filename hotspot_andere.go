//go:build !linux && !windows

package main

import (
	"errors"
	"net"
	"os/exec"
	"strings"
	"time"
)

// macOS lässt Programme keinen Hotspot öffnen. dicite! öffnet deshalb die
// passende Einstellung, sagt, was einzutragen ist, und erkennt beim nächsten
// Versuch, dass die Internetfreigabe läuft.

const hotspotWarnung = "Auf dem Mac musst du den Hotspot selbst einschalten. dicite! öffnet dir die passende Einstellung und sagt, was einzutragen ist."

func freigabeOeffnen() {
	_, _ = ausfuehren(10*time.Second, nil, "open", "x-apple.systempreferences:com.apple.Sharing-Settings.extension")
}

func hotspotOeffnen(int) (ip, hinweis string, err error) {
	if ip := freigabeIP(); ip != "" {
		return ip, "", nil
	}
	freigabeOeffnen()
	return "", "", errors.New("In den Systemeinstellungen unter „Freigaben“:\n" +
		"1. Bei „Internetfreigabe“ auf ⓘ klicken und „WLAN“ als Ziel wählen.\n" +
		"2. Bei den WLAN-Optionen Name „" + hotspotName + "“ und Passwort „" + hotspotPasswort + "“ eintragen.\n" +
		"3. Internetfreigabe einschalten und hier noch einmal auf „Hotspot öffnen“ klicken.")
}

// Die Internetfreigabe legt eine Brücke (bridge100) mit der Adresse 192.168.2.1 an.
func freigabeIP() string {
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if !strings.HasPrefix(i.Name, "bridge") || i.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := i.Addrs()
		if ip := ersteIPv4(addrs); strings.HasPrefix(ip, "192.168.2.") {
			return ip
		}
	}
	return ""
}

func hotspotSchliessen() error {
	if freigabeIP() == "" {
		return nil
	}
	freigabeOeffnen()
	return errors.New("Bitte die „Internetfreigabe“ in den Systemeinstellungen ausschalten.")
}

func ohneKonsole(*exec.Cmd) {}
