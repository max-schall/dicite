# Dicite!

**Dicite – lateinisch für „Sagt es!“**

Dicite! sammelt anonymes Feedback in Echtzeit – im Kurs, im Workshop, im Team oder auf einer Veranstaltung.
Ein Programm starten, alle scannen einen QR-Code und antworten mit dem Handy.
Die Ergebnisse erscheinen live auf den Folien am Beamer.

- **Keine Voraussetzungen:** eine Programmdatei je Betriebssystem, keine Installation, kein Konto, keine Cloud.
- **Anonym:** keine Namen, keine IP-Adressen. Freitext erscheint erst ab 5 Antworten.
- **Im lokalen Netz:** Laptop und Handys müssen im gleichen WLAN sein. Die Daten bleiben auf dem Laptop.
- **Zufallscode:** Jede Umfrage bekommt eine neue Adresse. Parallele Umfragen an anderen Rechnern stören sich nicht.
- **Export:** alle Antworten als CSV-Datei (öffnet direkt in Excel oder LibreOffice).

## Benutzen

1. Die passende Datei aus den Releases laden:

   | System | Datei |
   |---|---|
   | Windows | `dicite-windows.exe` (ARM-Geräte: `dicite-windows-arm.exe`) |
   | macOS (Intel und Apple-Chip) | `Dicite-macOS.zip` (entpacken, `Dicite.app` in „Programme“ ziehen) – oder `dicite-macos` (läuft im Terminal) |
   | Linux | `dicite-linux` (ARM: `dicite-linux-arm`) |

2. Doppelklick. Ein kleines Begrüßungsfenster öffnet sich. **Dicite! starten** – die Startseite öffnet sich im Browser.
3. Gruppe eingeben (z. B. „Workshop März“), Fragebogen wählen, **Umfrage starten**. Die Präsentation öffnet sich: `F` für Vollbild.
4. **Beenden:** im Begrüßungsfenster oder auf der Startseite **Dicite! beenden** – oder einfach das Begrüßungsfenster schließen.
   Antworten sind immer schon gespeichert. Ein zweiter Doppelklick, während Dicite! läuft, öffnet nur das Fenster wieder.

Das Begrüßungsfenster nutzt den vorhandenen Edge oder Chrome (Windows hat Edge immer). Ohne diese Browser
erscheint es als normaler Browser-Tab – dann beendet das Schließen dieses Tabs Dicite!.

### Beim ersten Start

Die Programme sind (noch) nicht signiert. Darum fragen die Systeme einmal nach:

- **Windows:** „Der Computer wurde durch Windows geschützt“ → *Weitere Informationen* → *Trotzdem ausführen*.
  Danach fragt die Firewall nach Netzwerkzugriff: **Zugriff zulassen** – sonst erreichen die Handys den Laptop nicht.
- **macOS:** Doppelklick wird abgelehnt → *Systemeinstellungen* → *Datenschutz & Sicherheit* → *Dennoch öffnen*.
  Meldet macOS, die App sei „beschädigt“, einmal im Terminal `xattr -cr /Applications/Dicite.app` ausführen
  (die App ist nur nicht bei Apple registriert). `Dicite.app` zeigt nur das Begrüßungsfenster, alles Weitere läuft im Browser.
- **Linux:** Datei ausführbar machen (`chmod +x dicite-linux`) oder im Dateimanager „Als Programm ausführen“ erlauben.

### Präsentation

| Taste | Wirkung |
|---|---|
| → / Leertaste / Presenter | nächste Folie |
| ← | vorherige Folie |
| F | Vollbild |
| Q | großer QR-Code auf jeder Folie |
| ↑ ↓ | Freitext scrollen |
| Klick auf Freitext | Antwort aus- oder einblenden |
| A | ausgeblendete Antworten gedimmt zeigen |
| E | Ergebnisse als CSV speichern |
| S | zurück zur Startseite |

### Eigene Fragebögen

Auf der Startseite **Neuen Fragebogen erstellen** – oder einen eingebauten Fragebogen **Als Vorlage nutzen**.
Im Editor lassen sich Fragen, Antworten und Antwortarten frei festlegen und sortieren:

| Antwortart | Beispiel |
|---|---|
| Skala (Zahlen) | 1–5 „gar nicht“ … „sehr“, oder Noten 1–6 („Kleinere Zahl ist besser“) |
| Eine Antwort wählen | Ja / Häufig / Manchmal / Nein – mit Vorlagen für häufige Antwortreihen |
| Mehrere Antworten wählen | „Was war besonders hilfreich?“ |
| Freitext | erscheint auf den Folien erst ab 5 Antworten |
| Zwischenüberschrift | gliedert den Fragebogen in Teile |

Eine Vorschau zeigt jede Frage so, wie sie auf dem Handy aussieht.

### Daten

Alles liegt im Ordner **`Dicite`** im Benutzerordner:

- `Antworten/` – eine Datei je Gruppe und Fragebogen. **Löschen** auf der Startseite entfernt eine Gruppe aus der Liste (die Datei bleibt als `….geloescht` zur Sicherheit liegen). Antworten bleiben über Neustarts erhalten.
  „Neue Runde beginnen“ archiviert sie und startet leer.
- `Fragen/` – die eigenen Fragebögen als `.json`-Datei (lassen sich auch von Hand bearbeiten, siehe `LIESMICH.txt` dort).

### Wenn sich Handys nicht verbinden

Manche WLANs (z. B. Gäste- oder Firmennetze) trennen Geräte voneinander. Dann den Hotspot eines Handys nutzen:
Laptop und alle Handys verbinden sich damit, danach Dicite! neu starten.

## Entwickeln

Benötigt nur [Go](https://go.dev) ab 1.27. Der Build nutzt keine weiteren Werkzeuge.

```sh
go run .                 # startet Dicite! lokal
./build.sh               # baut alle Programme nach dist/
```

Aufbau:

| Pfad | Inhalt |
|---|---|
| `main.go` | Start, Datenordner, Netzwerk, Browser öffnen, nur eine Instanz |
| `handler.go` | Webserver: Seiten für die Leitung (nur vom eigenen Rechner), Seiten für Teilnehmende (mit Zufallscode) |
| `umfrage.go` | Fragebögen, Antworten, Live-Stand, CSV |
| `editor.go` | eigene Fragebögen speichern und löschen, Gruppen löschen, Beenden |
| `fenster.go` | Begrüßungsfenster, Start auf Knopfdruck, Ende beim Schließen |
| `web/` | Startseite, Präsentation, Handy-Formular, Designsystem (Schriften, Logos, `dicite.css`) |
| `fragen/` | eingebaute Fragebögen |
| `tools/macuniversal/` | fügt die beiden macOS-Programme zu einer Datei zusammen |
| `tools/winicon/` | bettet das Programmsymbol in die Windows-Programme ein |
| `tools/macapp/` | packt `Dicite.app` mit Symbol als ZIP |
| `build/icons/` | das App-Symbol als PNG in allen Größen |

Gestaltung nach dem Dicite!-Designsystem (Tabula-Grün, Cera-Amber, Fraunces und Nunito).
Bewusste Abweichung: Der ausführliche Fragebogen enthält eine Note (1–6).

Für einen Rechner ohne Bildschirm: `dicite-linux --kein-browser` startet sofort ohne Fenster (Beenden mit `Strg+C`).
