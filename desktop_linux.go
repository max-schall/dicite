package main

import (
	"bytes"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed build/icons/icon-48.png build/icons/icon-128.png build/icons/icon-256.png build/icons/icon-512.png
var linuxIcons embed.FS

// imMenueEintragen legt unter Linux einen Eintrag im Anwendungsmenü an
// (~/.local/share/applications/dicite.desktop) samt Symbol, damit dicite!
// dort und in der Taskleiste mit seinem Symbol erscheint. Linux-Programmdateien
// selbst können kein Symbol tragen. Zeigt der Eintrag auf einen alten Ort,
// wird er beim nächsten Start aktualisiert.
func imMenueEintragen() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	// In einer AppImage läuft das Programm aus einem vorübergehend eingehängten
	// Ordner; der Menüeintrag muss auf die .AppImage-Datei selbst zeigen.
	if a := os.Getenv("APPIMAGE"); a != "" {
		exe = a
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	if strings.Contains(exe, "go-build") { // „go run“: kein dauerhafter Ort
		return
	}
	daten := os.Getenv("XDG_DATA_HOME")
	if daten == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		daten = filepath.Join(home, ".local", "share")
	}
	for _, g := range []string{"48", "128", "256", "512"} {
		b, _ := linuxIcons.ReadFile("build/icons/icon-" + g + ".png")
		schreibenWennAnders(filepath.Join(daten, "icons", "hicolor", g+"x"+g, "apps", "dicite.png"), b, 0o644)
	}
	maskiert := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`).Replace(exe)
	eintrag := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=dicite!
Comment=Anonymes Live-Feedback per Handy
Exec="%s"
Icon=dicite
Terminal=false
Categories=Office;
StartupWMClass=dicite
`, maskiert)
	schreibenWennAnders(filepath.Join(daten, "applications", "dicite.desktop"), []byte(eintrag), 0o755)
}

func schreibenWennAnders(pfad string, inhalt []byte, modus os.FileMode) {
	if alt, err := os.ReadFile(pfad); err == nil && bytes.Equal(alt, inhalt) {
		return
	}
	if os.MkdirAll(filepath.Dir(pfad), 0o755) == nil {
		_ = os.WriteFile(pfad, inhalt, modus)
	}
}
