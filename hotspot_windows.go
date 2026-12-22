package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
)

// Unter Windows über den eingebauten „Mobilen Hotspot“ (WinRT, per PowerShell).
// Name und Passwort, die dort vorher eingestellt waren, kommen beim Schließen zurück.

const hotspotWarnung = "dicite! schaltet dafür den Mobilen Hotspot von Windows ein. Er teilt auch die Internetverbindung des Laptops."

var hotspotAlt struct{ Ssid, Pass string }

const psGrundlage = `
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false
try {
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$alle = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 }
$mitWert = @($alle | Where-Object { $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`1" + `' })[0]
$ohneWert = @($alle | Where-Object { $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncAction' })[0]
$null = [Windows.Networking.NetworkOperators.NetworkOperatorTetheringManager, Windows.Networking.NetworkOperators, ContentType = WindowsRuntime]
$null = [Windows.Networking.NetworkOperators.NetworkOperatorTetheringOperationResult, Windows.Networking.NetworkOperators, ContentType = WindowsRuntime]
$null = [Windows.Networking.Connectivity.NetworkInformation, Windows.Networking.Connectivity, ContentType = WindowsRuntime]
function Schalten($vorgang) {
  $t = $mitWert.MakeGenericMethod([Windows.Networking.NetworkOperators.NetworkOperatorTetheringOperationResult]).Invoke($null, @($vorgang))
  $null = $t.Wait(30000)
  if ("$($t.Result.Status)" -ne 'Success') { throw "$($t.Result.Status) $($t.Result.AdditionalErrorMessage)" }
}
function Einrichten($m, $ssid, $pass) {
  $c = $m.GetCurrentAccessPointConfiguration()
  $c.Ssid = $ssid
  $c.Passphrase = $pass
  $null = $ohneWert.Invoke($null, @($m.ConfigureAccessPointAsync($c))).Wait(30000)
}
$profil = [Windows.Networking.Connectivity.NetworkInformation]::GetInternetConnectionProfile()
if ($null -eq $profil) { $profil = @([Windows.Networking.Connectivity.NetworkInformation]::GetConnectionProfiles())[0] }
if ($null -eq $profil) { throw 'KEINNETZ' }
$m = [Windows.Networking.NetworkOperators.NetworkOperatorTetheringManager]::CreateFromConnectionProfile($profil)
`

const psEnde = `
} catch {
  $e = $_.Exception
  while ($e.InnerException) { $e = $e.InnerException }
  [Console]::Error.WriteLine($e.Message)
  exit 1
}
`

const psOeffnen = `
$c = $m.GetCurrentAccessPointConfiguration()
$alt = @{ Ssid = "$($c.Ssid)"; Pass = "$($c.Passphrase)" } | ConvertTo-Json -Compress
if ("$($m.TetheringOperationalState)" -eq 'On') { Schalten $m.StopTetheringAsync() }
Einrichten $m $env:DICITE_SSID $env:DICITE_PASS
Schalten $m.StartTetheringAsync()
[Console]::Out.WriteLine($alt)
`

const psSchliessen = `
if ("$($m.TetheringOperationalState)" -eq 'On') { Schalten $m.StopTetheringAsync() }
if ($env:DICITE_SSID) { Einrichten $m $env:DICITE_SSID $env:DICITE_PASS }
`

func powershell(skript, ssid, pass string) (string, error) {
	var b []byte
	for _, c := range utf16.Encode([]rune(psGrundlage + skript + psEnde)) {
		b = append(b, byte(c), byte(c>>8))
	}
	return ausfuehren(90*time.Second, []string{"DICITE_SSID=" + ssid, "DICITE_PASS=" + pass},
		"powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(b))
}

func hotspotOeffnen(int) (ip, hinweis string, err error) {
	vorher := eigeneIPs()
	out, err := powershell(psOeffnen, hotspotName, hotspotPasswort)
	if err != nil {
		if strings.Contains(err.Error(), "KEINNETZ") {
			return "", "", errors.New("Windows öffnet den Hotspot nur, wenn der Laptop selbst mit einem Netzwerk verbunden ist. Bitte zuerst verbinden oder den Hotspot eines Handys nehmen.")
		}
		return "", "", fmt.Errorf("Windows konnte den Mobilen Hotspot nicht öffnen: %w", err)
	}
	var alt struct{ Ssid, Pass string }
	if json.Unmarshal([]byte(out), &alt) == nil && alt.Ssid != hotspotName {
		hotspotAlt = alt
	}
	const ueblich = "192.168.137.1" // Adresse des Mobilen Hotspots, wenn niemand sie geändert hat
	for i := 0; i < 40; i++ {
		jetzt := eigeneIPs()
		if jetzt[ueblich] {
			return ueblich, "", nil
		}
		if i >= 10 {
			for neu := range jetzt {
				if !vorher[neu] && strings.Count(neu, ".") == 3 && !strings.HasPrefix(neu, "169.254.") {
					return neu, "", nil
				}
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	_ = hotspotSchliessen()
	return "", "", errors.New("Der Hotspot hat keine Adresse bekommen. Bitte noch einmal versuchen.")
}

func hotspotSchliessen() error {
	if _, err := powershell(psSchliessen, hotspotAlt.Ssid, hotspotAlt.Pass); err != nil {
		return fmt.Errorf("Der Hotspot ließ sich nicht schließen, bitte in den Windows-Einstellungen ausschalten: %w", err)
	}
	return nil
}

// ohneKonsole verhindert, dass kurz ein schwarzes Fenster aufblitzt.
func ohneKonsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
