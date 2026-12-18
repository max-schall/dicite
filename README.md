<p align="center"><img src="web/logos/dicite-lockup.svg" alt="dicite!" width="280"></p>

dicite! ist ein kleines Programm für anonymes Feedback. Du startest es auf deinem Laptop, alle im Raum scannen einen QR-Code und füllen auf dem Handy einen kurzen Fragebogen aus. Die Antworten tauchen sofort auf den Folien am Beamer auf.

Es läuft komplett im eigenen WLAN. Es braucht keine Installation, kein Konto und keinen Server im Internet, und die Antworten verlassen das eigene Gerät nicht. Namen werden nicht abgefragt und IP-Adressen nicht gespeichert. Freitext-Antworten zeigt dicite! erst, wenn mindestens fünf Leute geantwortet haben, damit niemand an seiner Schreibweise erkannt wird.

## Download

Die Programme gibt es unter [Releases](https://github.com/max-schall/dicite/releases/latest):

| System | Datei |
|---|---|
| Windows | `dicite-windows.exe` (für ARM-Geräte `dicite-windows-arm.exe`) |
| macOS | `dicite-macos.zip` entpacken und `dicite.app` in den Programme-Ordner ziehen |
| Linux | `dicite-linux.AppImage` (für ARM `dicite-linux-arm.AppImage`) |

### Beim ersten Start

Die Programme sind nicht signiert, deshalb fragt das Betriebssystem beim ersten Mal nach.

**Windows** zeigt „Der Computer wurde durch Windows geschützt“. Auf *Weitere Informationen* und dann *Trotzdem ausführen* klicken. Danach fragt die Firewall, ob dicite! ins Netzwerk darf. Hier *Zugriff zulassen* wählen, sonst kommen die Handys nicht durch.

**macOS** lässt die App beim ersten Doppelklick nicht starten. Unter *Systemeinstellungen → Datenschutz & Sicherheit* gibt es dann den Knopf *Dennoch öffnen*. Wenn macOS behauptet, die App sei beschädigt, hilft einmal im Terminal:

```sh
xattr -cr /Applications/dicite.app
```

**Linux:** Die Datei ausführbar machen (Rechtsklick → *Eigenschaften* → *Ausführbar*, oder `chmod +x dicite-linux.AppImage`) und starten. Beim ersten Start trägt sich dicite! mit Symbol ins Anwendungsmenü ein, danach lässt es sich von dort starten. Ob die Datei selbst im Dateimanager ihr Symbol zeigt, hängt vom Dateimanager ab. Für Server ohne Bildschirm gibt es weiterhin die einfachen Programmdateien `dicite-linux` und `dicite-linux-arm`.

## So läuft eine Umfrage

1. dicite! per Doppelklick öffnen. Es erscheint ein kleines Fenster, dort auf **dicite! starten** klicken.
2. Im Browser öffnet sich die Startseite. Einen Namen für die Gruppe eintragen (z. B. „Workshop März“), einen Fragebogen auswählen und **Umfrage starten** klicken.
3. Die Präsentation geht auf. Mit `F` wird sie bildschirmfüllend. Die erste Folie zeigt den QR-Code.
4. Zum Schluss das kleine Fenster schließen oder auf **dicite! beenden** klicken. Gespeichert wird jede Antwort sofort, es geht also nichts verloren.

Das Fenster aus Schritt 1 ist Edge oder Chrome ohne Adressleiste. Ist keiner der beiden installiert, öffnet es sich als normaler Tab. Dann beendet das Schließen dieses Tabs dicite!.

Handys und Laptop müssen im selben WLAN sein. Manche Gäste- oder Firmennetze lassen die Geräte nicht miteinander reden. In dem Fall einfach den Hotspot eines Handys aufmachen, alle damit verbinden und dicite! neu starten.

### Tasten in der Präsentation

| Taste | |
|---|---|
| → oder Leertaste | nächste Folie (Presenter funktionieren auch) |
| ← | vorherige Folie |
| F | Vollbild |
| Q | QR-Code auf jeder Folie einblenden |
| ↑ ↓ | durch Freitext-Antworten scrollen |
| Klick auf eine Antwort | Freitext ausblenden, z. B. wenn etwas Unpassendes dabei ist |
| A | ausgeblendete Antworten wieder (blass) zeigen |
| E | Ergebnisse als CSV speichern |
| S | zurück zur Startseite |

## Eigene Fragebögen

Zwei Fragebögen sind eingebaut. Eigene legst du auf der Startseite über **Neuen Fragebogen erstellen** an, oder du nimmst einen vorhandenen als Vorlage. Pro Frage lässt sich wählen:

- **Skala:** z. B. 1 bis 5 mit Beschriftung an beiden Enden. Für Noten gibt es „Kleinere Zahl ist besser“.
- **Eine Antwort wählen** und **Mehrere Antworten wählen:** mit eigenen Antworten oder fertigen Reihen wie „Ja / Häufig / Manchmal / Nein“.
- **Freitext**
- **Zwischenüberschrift**, um längere Fragebögen zu gliedern.

## Wo die Daten liegen

Alles landet im Ordner `dicite` in deinem Benutzerordner. In `Antworten` liegt pro Gruppe und Fragebogen eine Datei, in `Fragen` die eigenen Fragebögen. Die CSV-Datei für Excel oder LibreOffice gibt es auf der letzten Folie oder auf der Startseite bei jeder Gruppe.

Wer eine Gruppe auf der Startseite löscht, löscht nicht wirklich: Die Datei wird nur umbenannt (Endung `.geloescht`) und lässt sich zurückholen. Genauso bei „Neue Runde beginnen“, dort werden die alten Antworten archiviert.

## Selbst bauen

Du brauchst nur [Go](https://go.dev) ab Version 1.27.

```sh
go run .        # startet dicite! direkt aus dem Quellcode
./build.sh      # baut die Programme für alle Systeme nach dist/
```

`build.sh` kommt bis auf die AppImages ohne weitere Werkzeuge aus. Für die AppImages braucht es `mksquashfs` (Paket `squashfs-tools`), fehlt es, werden sie übersprungen. Das Windows-Symbol, die macOS-App und die gemeinsame Datei für Intel- und Apple-Macs erzeugen die kleinen Programme in `tools/`.

Kurzer Überblick über den Code: `main.go` startet alles, `fenster.go` ist das Startfenster, `handler.go` der Webserver, `umfrage.go` verwaltet Antworten und CSV-Export, `editor.go` speichert eigene Fragebögen. Die Seiten selbst liegen in `web/`, die eingebauten Fragebögen in `fragen/`.

Auf einem Rechner ohne Bildschirm startet `dicite-linux --kein-browser` sofort ohne Fenster. Beenden dann mit `Strg+C`.
