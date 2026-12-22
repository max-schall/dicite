<p align="center"><img src="web/logos/dicite-lockup.svg" alt="dicite!" width="280"></p>

dicite! ist ein kleines Programm für anonymes Feedback. Du startest es auf deinem Laptop, alle im Raum scannen einen QR-Code und füllen auf dem Handy einen kurzen Fragebogen aus. Die Antworten tauchen sofort auf den Folien am Beamer auf.

Es läuft komplett im eigenen WLAN. Es braucht keine Installation, kein Konto und keinen Server im Internet, und die Antworten verlassen das eigene Gerät nicht. Namen werden nicht abgefragt (außer im Quiz, für die Bestenliste) und IP-Adressen nicht gespeichert. Freitext, Wortwolken, hochgeladene Bilder und Fragen aus der Fragerunde zeigt dicite! erst, wenn mindestens fünf Leute mitgemacht haben, damit niemand an seiner Schreibweise erkannt wird. Wer es bei einer kleinen Gruppe trotzdem sehen will, doppelklickt auf die Folie.

## Download

Die Programme gibt es unter [Releases](https://github.com/max-schall/dicite/releases/latest):

| System | Datei |
|---|---|
| Windows | `dicite-windows.exe` |
| macOS | `dicite-macos.zip` entpacken und `dicite.app` in den Programme-Ordner ziehen |
| Linux | `dicite-linux.AppImage` |

### Beim ersten Start

Die Programme sind nicht signiert, deshalb fragt das Betriebssystem beim ersten Mal nach.

**Windows** zeigt „Der Computer wurde durch Windows geschützt“. Auf *Weitere Informationen* und dann *Trotzdem ausführen* klicken. Danach fragt die Firewall, ob dicite! ins Netzwerk darf. Hier *Zugriff zulassen* wählen, sonst kommen die Handys nicht durch.

**macOS** lässt die App beim ersten Doppelklick nicht starten. Unter *Systemeinstellungen → Datenschutz & Sicherheit* gibt es dann den Knopf *Dennoch öffnen*. Wenn macOS behauptet, die App sei beschädigt, hilft einmal im Terminal:

```sh
xattr -cr /Applications/dicite.app
```

**Linux:** Die Datei ausführbar machen (Rechtsklick → *Eigenschaften* → *Ausführbar*, oder `chmod +x dicite-linux.AppImage`) und starten. Beim ersten Start trägt sich dicite! mit Symbol ins Anwendungsmenü ein, danach lässt es sich von dort starten. Ob die Datei selbst im Dateimanager ihr Symbol zeigt, hängt vom Dateimanager ab. Für Server ohne Bildschirm gibt es weiterhin die einfache Programmdatei `dicite-linux`.

## So läuft eine Umfrage

1. dicite! per Doppelklick öffnen. Es erscheint ein kleines Fenster, dort auf **dicite! starten** klicken.
2. Im Browser öffnet sich die Startseite. Einen Namen für die Gruppe eintragen (z. B. „Workshop März“), einen Fragebogen auswählen und **Umfrage starten** klicken.
3. Die Präsentation geht auf. Mit `F` wird sie bildschirmfüllend. Die erste Folie zeigt den QR-Code.
4. Zum Schluss das kleine Fenster schließen oder auf **dicite! beenden** klicken. Gespeichert wird jede Antwort sofort, es geht also nichts verloren.

Das Fenster aus Schritt 1 ist Edge oder Chrome ohne Adressleiste. Ist keiner der beiden installiert, öffnet es sich als normaler Tab. Dann beendet das Schließen dieses Tabs dicite!.

Handys und Laptop müssen im selben WLAN sein. Manche Gäste- oder Firmennetze lassen die Geräte nicht miteinander reden. In dem Fall öffnet dicite! einen eigenen Hotspot:

### Hotspot

1. Auf der ersten Folie auf **Hotspot öffnen** klicken (oder `H` drücken) und bestätigen.
2. Die Folie zeigt einen QR-Code für das WLAN `dicite` (Passwort `dicite123`). Alle scannen ihn. Meldet ein Handy „kein Internet“, trotzdem verbunden bleiben.
3. Sind alle drin, auf **Alle sind im WLAN** klicken. Jetzt erscheint der QR-Code zur Umfrage.

Mit `H` kommt der WLAN-Code für Nachzügler wieder, dort lässt sich der Hotspot auch schließen. Beim Beenden schließt dicite! ihn von selbst. Hat der Laptop über einen anderen Weg Internet, z. B. per Kabel, können die Handys im Hotspot es mitbenutzen.

- **Windows** nutzt den eingebauten Mobilen Hotspot. Dafür muss der Laptop selbst mit einem Netzwerk verbunden sein.
- **Linux** braucht den NetworkManager. Der Laptop verlässt so lange sein WLAN. Unter Fedora und ähnlichen Systemen fragt das System nach dem Passwort, damit die Firewall die Handys durchlässt.
- **macOS** erlaubt Programmen das nicht. dicite! öffnet die Einstellung *Internetfreigabe* und zeigt, was dort einzutragen ist. Ausschalten musst du sie auch selbst.

Klappt das nicht, geht auch der Hotspot eines Handys: alle damit verbinden und dicite! neu starten.

### Tasten in der Präsentation

| Taste | |
|---|---|
| → oder Leertaste | nächste Folie (Presenter funktionieren auch) |
| ← | vorherige Folie |
| F | Vollbild |
| Q | QR-Code auf jeder Folie einblenden |
| H | Hotspot öffnen oder den WLAN-Code zeigen |
| ↑ ↓ | durch Freitext-Antworten, Dateien oder Fragen scrollen |
| Klick auf eine Antwort | Freitext, Wort, Datei oder Frage ausblenden, z. B. wenn etwas Unpassendes dabei ist |
| Doppelklick auf die Folie | Antworten schon vor der fünften zeigen (nochmal doppelklicken sperrt wieder) |
| A | ausgeblendete Antworten wieder (blass) zeigen |
| E | Ergebnisse als CSV speichern |
| S | zurück zur Startseite |

## Eigene Fragebögen

dicite! bringt keine fertigen Fragebögen mit. Du legst sie auf der Startseite über **Neuen Fragebogen erstellen** an oder nimmst einen vorhandenen als Vorlage. Mit **Exportieren** wird ein Fragebogen zur Datei, die du weitergeben kannst; mit **Importieren** übernimmst du so eine Datei. Pro Frage lässt sich wählen:

- **Skala:** z. B. 1 bis 5 mit Beschriftung an beiden Enden. Für Noten gibt es „Kleinere Zahl ist besser“.
- **Mehrere Aussagen auf einer Skala:** z. B. „Tempo“, „Material“ und „Klima“ je von 1 bis 5. Auf der Folie als Balken oder als **Zielscheibe**, bei der die beste Zahl in der Mitte liegt.
- **Eine Antwort wählen** und **Mehrere Antworten wählen:** mit eigenen Antworten oder fertigen Reihen wie „Ja / Häufig / Manchmal / Nein“.
- **Rangfolge:** Antworten mit Pfeilen sortieren. Die Folie zeigt den durchschnittlichen Platz.
- **Punkte verteilen:** z. B. 100 Punkte auf mehrere Antworten. Die Folie zeigt die durchschnittlichen Punkte.
- **Weiterempfehlung (0–10):** die bekannte Frage „Wie wahrscheinlich würdest du … empfehlen?“ mit Net Promoter Score auf der Folie.
- **Freitext** und **Wortwolke** (bis zu fünf kurze Wörter pro Person, häufige Wörter erscheinen größer).
- **Terminfindung:** den besten Zeitpunkt für etwas finden. Entweder Termine vorgeben (einzeln oder mehrere auf einmal, z. B. „alle Werktage vom 1. bis 12. März, 14–16 Uhr“), zu denen alle ✓ passt, ? notfalls oder ✗ geht nicht sagen. Oder alle tragen ein, wann sie Zeit haben, und dicite! sucht die Zeitfenster, in denen die meisten für die gewünschte Dauer am Stück können. Beides lässt sich kombinieren, auch nur mit ganzen Tagen.
- **Datei hochladen:** bis 10 MB, z. B. ein Foto vom Arbeitsergebnis. Bilder erscheinen auf der Folie, andere Dateien lassen sich herunterladen. Der Dateiname wird nicht gespeichert, die Dateien liegen im Ordner `Dateien`.
- **Fragerunde:** Alle können live Fragen stellen und die Fragen der anderen mit ▲ unterstützen. Die Folie sortiert nach Stimmen.
- **Zwischenüberschrift**, um längere Fragebögen zu gliedern.

Jede Frage kann **Pflichtfrage** sein.

**Verzweigungen:** Fragen mit einer oder mehreren Antworten, Skalen und die Weiterempfehlung können sich verzweigen. Im Editor erscheinen die Zweige nebeneinander. Jeder Zweig gehört zu bestimmten Antworten und hat eigene Fragen, die sich wiederum verzweigen können. Unter den Zweigen laufen die Wege wieder zusammen. Ein Zweig kann den Fragebogen auch beenden. So bekommen z. B. nur die, die „Nein“ gesagt haben, eine Zusatzfrage, und danach geht es für alle gemeinsam weiter. Auf dem Handy erscheinen die Fragen eines Zweigs erst bei passender Antwort, auf den Folien steht dazu „nur bei …“.

### Quiz

Stellst du im Fragebogen die Art auf **Quiz**, geben alle am Handy zuerst einen Namen ein. Nur im Quiz werden Namen abgefragt. Bei „Eine Antwort wählen“ und „Mehrere Antworten wählen“ markierst du die richtigen Antworten; jede richtig beantwortete Frage bringt einen Punkt. Die Folien zeigen die richtige Antwort, am Ende kommt die Bestenliste. In der CSV-Datei stehen Name und Punkte mit dabei.

### Vergleich mit der letzten Runde

Startest du eine Gruppe mit **Neue Runde beginnen**, zeigen die Folien neben den neuen Ergebnissen die der letzten Runde, z. B. „Letzte Runde (12.03.2026): 3,8 ▲ +0,4“.

## Wo die Daten liegen

Alles landet im Ordner `dicite` in deinem Benutzerordner. In `Antworten` liegt pro Gruppe und Fragebogen eine Datei, in `Fragen` die eigenen Fragebögen und in `Dateien` hochgeladene Dateien. Die CSV-Datei für Excel oder LibreOffice gibt es auf der letzten Folie oder auf der Startseite bei jeder Gruppe.

Wer eine Gruppe auf der Startseite löscht, löscht nicht wirklich: Die Datei wird nur umbenannt (Endung `.geloescht`) und lässt sich zurückholen. Genauso bei „Neue Runde beginnen“, dort werden die alten Antworten archiviert.

## Selbst bauen

Du brauchst nur [Go](https://go.dev) ab Version 1.27.

```sh
go run .        # startet dicite! direkt aus dem Quellcode
./build.sh      # baut die Programme für alle Systeme nach dist/
```

`build.sh` kommt bis auf die AppImage ohne weitere Werkzeuge aus. Für die AppImage braucht es `mksquashfs` (Paket `squashfs-tools`), fehlt es, wird sie übersprungen. Das Windows-Symbol, die macOS-App und die gemeinsame Datei für Intel- und Apple-Macs erzeugen die kleinen Programme in `tools/`.

Kurzer Überblick über den Code: `main.go` startet alles, `fenster.go` ist das Startfenster, `handler.go` der Webserver, `hotspot.go` (mit einer Datei je System) der Hotspot, `umfrage.go` verwaltet Antworten und CSV-Export, `editor.go` speichert die Fragebögen. Die Seiten selbst liegen in `web/`.

Auf einem Rechner ohne Bildschirm startet `dicite-linux --kein-browser` sofort ohne Fenster. Beenden dann mit `Strg+C`.

Die Versionsnummer steht unten im Startfenster und auf der Startseite. `build.sh` nimmt sie aus dem Git-Tag (z. B. `v1.1`), mit `VERSION=1.2 ./build.sh` lässt sie sich auch selbst setzen. Aus dem Quellcode gestartet heißt sie `dev`.

## Lizenz

dicite! ist freie Software unter der [MIT-Lizenz](LICENSE): Du darfst es benutzen, verändern und weitergeben, auch kommerziell, solange der Lizenzhinweis erhalten bleibt. Die Schriften in `web/fonts` (Fraunces und Nunito) stehen unter der SIL Open Font License 1.1, siehe `web/fonts/LIZENZ.txt`.
