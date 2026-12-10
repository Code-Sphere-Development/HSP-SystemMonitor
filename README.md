# HSP-SystemMonitor

Systemmonitor-Plugin für HomeSphere. Es macht sichtbar, was sich über den Rechner messen lässt, auf dem HomeSphere läuft (Server,
Mini-PC, Raspberry Pi, VM, Container): als Sensoren eines Geräts **System**. Die Werte lassen sich auf Dashboards zeigen, in der
Historie und den Statistiken auswerten und in Automationen nutzen (z. B. „Datenträger > 90 % belegt → benachrichtigen“).
Plugin-ID: `systemmonitor`. Gemessen wird mit [gopsutil](https://github.com/shirou/gopsutil) (BSD-3), ohne cgo und ohne externe
Programme (was gopsutil selbst aufruft, ausgenommen).

## Was gemessen wird

Eine Funktion gibt es nur, wenn die Plattform den Wert liefert: keine erfundenen Nullen. Namen folgen der Systemsprache (de/en),
auch die dynamischen („Datenträger /data belegt“, „Netzwerk eth0 Empfang“). Funktionen mit *Diagnose* sind nach der Installation
ausgeschaltet; ein Administrator kann sie einschalten.

| Bereich | Funktionen | Takt |
|---|---|---|
| CPU | Auslastung gesamt (%), Last 1/5/15 Min., Takt (MHz, nur Linux mit cpufreq); *Diagnose:* Auslastung je Kern, Modell, Kerne, Threads | schnell (Modell: langsam) |
| Temperaturen | **CPU-Temperatur** (heißester CPU-Sensor, °C); *Diagnose:* jeder weitere Sensor, den gopsutil meldet | schnell |
| Arbeitsspeicher | Auslastung (%), belegt, verfügbar, gesamt (GiB); Swap: Auslastung, belegt, gesamt (nur wenn es Swap gibt) | schnell |
| Datenträger | je Einhängepunkt: belegt (%), belegter Platz, freier Platz, Größe (GiB); je physischem Laufwerk: Lesen und Schreiben (MB/s) | Belegung langsam, E/A schnell |
| Netzwerk | je Karte: Empfang und Senden (Mbit/s), empfangen und gesendet gesamt (GiB, zählend), Verbindung (an/aus); *Diagnose:* primäre IPv4-Adresse | schnell |
| System | Betriebszeit (s), Startzeitpunkt, Prozesse, angemeldete Benutzer (wenn verfügbar); *Diagnose:* Betriebssystem, Distribution, Kernel, Architektur, Hostname | langsam |
| Akku | Ladestand (%) und „lädt“ (nur mit Akku, nur Linux) | langsam |
| Umgebung | *Diagnose:* „Umgebung“ (Docker, Podman, LXC, Kubernetes), nur wenn das Plugin in einem Container läuft | langsam |

Das Gerät heißt beim ersten Start wie der Rechner (Hostname) und lässt sich umbenennen.

**Raten** (Netzwerk, Laufwerke) kommen aus der Differenz zweier Abfragen. Die erste Abfrage nach dem Start liefert noch keinen Wert
(die Funktion ist da, der Wert „unbekannt“). Springt ein Zähler zurück (Neustart, Überlauf), wird dieser eine Wert übersprungen.
Der Netzwerk-Verbrauch lässt sich über die zählenden Summen („empfangen/gesendet gesamt“) in den Statistiken als Verbrauch je Stunde
auswerten; ein Zählerrücksprung gilt dort als Neubeginn.

**Langzeit-Diagramme:** HomeSphere verdichtet jeden numerischen Sensorwert zu Statistiken (Minimum, Maximum, Mittel je Stunde, bei
zählenden Werten der Zuwachs). Das Plugin muss dafür nichts Besonderes melden.

**Verschwinden und Erscheinen:** Eine neue Karte oder ein neuer Datenträger erscheint bei der nächsten Abfrage. Fehlt etwas bei
der ersten langsamen Abfrage, wird die Funktion „nicht verfügbar“; fehlt es bei der zweiten ebenfalls, wird sie entfernt (wer
einen Datenträger oder eine Karte ausblendet, sieht sie sofort verschwinden). Kann eine Quelle gerade nicht gelesen werden
(z. B. ein hängendes Netzlaufwerk), bleiben die Funktionen bestehen und sind „nicht verfügbar“, statt zu verschwinden. Das Plugin
merkt sich seine Funktionen im Datenverzeichnis, damit ein Neustart nichts entfernt und neu anlegt (die Historie bliebe sonst
nicht erhalten).

## Installation

In HomeSphere unter **Verwaltung → Erweiterungen → Plugins → Von GitHub installieren** die Repo-URL
`https://github.com/Code-Sphere-Development/HSP-SystemMonitor` eintragen. HomeSphere lädt das Paket des neuesten Releases für die
eigene Plattform (linux/amd64, linux/arm64 oder darwin/arm64 für die Entwicklung auf dem Mac), installiert es deaktiviert und sucht
danach alle 6 Stunden nach neuen Releases. Die Pakete sind nicht signiert: nur aus diesem Repo installieren.

Danach unter Verwaltung → Plugins → Systemmonitor aktivieren. Eine Konfiguration ist nicht nötig.

## Einstellungen

| Schlüssel | Bedeutung | Standard |
|---|---|---|
| `poll_seconds` | Abfrageintervall der schnellen Werte (CPU, Speicher, Netzwerkraten, Last, Temperaturen), 5–3600 s | 30 |
| `slow_poll_minutes` | Abfrageintervall der langsamen Werte (Datenträger, Betriebssystem, Prozesse, Akku, Liste der Datenträger), 1–1440 min | 5 |
| `exclude_mounts` | Datenträger ausblenden: ein Einhängepunkt je Zeile, `*` als Platzhalter (auch über `/` hinweg), z. B. `/mnt/backup` oder `/media/*` | leer |
| `exclude_interfaces` | Netzwerkkarten ausblenden: ein Name je Zeile, `*` als Platzhalter, z. B. `wlan0` oder `tap*` | leer |

Beide Listen nehmen auch einen Text mit Kommas entgegen. Eigene Einträge kommen **zu** den eingebauten Ausschlüssen hinzu:

- **Datenträger** immer ausgeblendet: virtuelle und Pseudo-Dateisysteme (`tmpfs`, `devtmpfs`, `overlay`, `squashfs`, `proc`, `sysfs`,
  `cgroup`/`cgroup2`, `autofs`, `devpts`, `fusectl`, `nsfs` u. a.), Einhängepunkte unter `/proc`, `/sys`, `/dev`, `/run`, Snap-
  und Docker-Speicher (`/snap/*`, `/var/lib/docker/*`), Loop-, RAM- und zram-Geräte, in Containern die eingehängten Dateien
  `/etc/hosts`, `/etc/hostname`, `/etc/resolv.conf` und auf dem Mac die versteckten Volumes (`/System/Volumes/VM`, `Preboot`,
  `Update` …). Ein Gerät, das mehrfach eingehängt ist (Bind-Mounts, btrfs-Subvolumes), zählt einmal, am kürzesten Einhängepunkt.
- **Netzwerkkarten** immer ausgeblendet: `lo`, `lo0`, `docker*`, `veth*`, `br-*`, `virbr*`, `utun*` sowie die Mac-Hilfskarten
  `awdl*`, `llw*`, `anpi*`, `gif*`, `stf*`. Tailscale (`tailscale0`) bleibt sichtbar.

Eine Änderung der Einstellungen gilt sofort; ausgeblendete Funktionen verschwinden mit der nächsten (sofort ausgelösten)
langsamen Abfrage.

## Docker und LXC

Läuft HomeSphere in einem Container, beschreiben die Werte zunächst **den Container** (seine CPU-Zeit, sein Speicherlimit nur
teilweise, seine Netzwerkkarten), nicht den Rechner. Das Plugin erkennt Docker, Podman, LXC und Kubernetes (`/.dockerenv`,
`/run/.containerenv`, `/proc/1/cgroup`, `/proc/1/environ`) und zeigt es als Diagnose-Sensor „Umgebung“ an.

Damit die Werte den **Host** beschreiben, bekommt der Container die Verzeichnisse des Hosts nur lesend und gopsutils Umgebungs-
variablen `HOST_PROC`, `HOST_SYS`, `HOST_ETC` (auch `HOST_VAR`, `HOST_RUN`, `HOST_DEV`) zeigen darauf. Für die Datenträger
des Hosts gehört das Wurzelverzeichnis des Hosts an einen festen Ort, den `HOST_ROOT` nennt (das Plugin stellt ihn den
Einhängepunkten voran, wenn es deren Belegung liest):

```yaml
services:
  homesphere:
    image: ghcr.io/code-sphere-development/homesphere:latest   # Beispiel: das eigene Image eintragen
    network_mode: host        # sonst sind es die Netzwerkkarten des Containers
    pid: host                 # Prozesse und Zähler des Hosts
    environment:
      HOST_PROC: /host/proc
      HOST_SYS: /host/sys
      HOST_ETC: /host/etc
      HOST_ROOT: /host/root
    volumes:
      - /proc:/host/proc:ro
      - /sys:/host/sys:ro
      - /etc:/host/etc:ro
      - /:/host/root:ro,rslave     # Belegung der Datenträger des Hosts
```

Hinweise:

- Ohne `network_mode: host` zeigt das Netzwerk die Karten des Containers; `/proc/net` wird auch mit `HOST_PROC` aus dem
  Netzwerk-Namensraum des lesenden Prozesses gelesen.
- Die Temperaturen kommen aus `HOST_SYS` (`/sys/class/hwmon`), der Takt und der Akku ebenfalls.
- In einem **LXC**-Container (Proxmox) sind `/proc` und `/sys` meist so weit durchgereicht, dass Betriebszeit und Last stimmen;
  Temperaturen und Takt des Hosts sieht der Container in der Regel nicht. Mit LXCFS zeigen CPU- und Speicherwerte den
  Container.
- Das Plugin braucht keine Rechte: lesender Zugriff genügt, es startet keine Programme und schreibt nur in sein
  Datenverzeichnis.

## Unterschiede der Plattformen

| | Linux | macOS (darwin/arm64) |
|---|---|---|
| CPU, Last, Speicher, Swap | ja | ja |
| CPU-Takt | ja, mit cpufreq (Mittel der aktuellen Takte) | nein |
| Temperaturen | über hwmon (`coretemp`, `k10temp`, Raspberry Pi `cpu_thermal` …); in VMs oft keine | begrenzt: die Sensoren, die macOS ohne Sondertreiber herausgibt (Apple Silicon: `pmu tdie*`); keine Lüfter |
| Datenträger-E/A (Lesen/Schreiben) | ja | nicht ohne cgo: die Funktionen fehlen |
| Akku | ja (`/sys/class/power_supply`) | nein |
| Angemeldete Benutzer | ja (utmp) | je nach System |
| Prozesse | ja | ja |

Wo ein Wert fehlt, fehlt die Funktion: Es gibt keine Dummy-Werte.

## Selten ändernde Werte und die Wartungsmeldung

Das Plugin meldet nur Änderungen. Werte, die sich praktisch nie ändern (Betriebssystem, Kernel, Hostname, CPU-Modell,
Kerne/Threads, Startzeit, Gesamtgrößen von Speicher, Swap und Datenträgern), sind deshalb mit dem Attribut
`report_on_change` gekennzeichnet. Der Kern meldet sie nicht als "meldet sich nicht mehr", solange das Plugin andere
Werte desselben Geräts (CPU-Last, Laufzeit …) meldet. Alle übrigen Werte werden einzeln überwacht (Standard: 6 Stunden;
pro Capability in der Verwaltung über `stale_after_seconds` änderbar).

## Sicherheit und Datenschutz

Das Plugin liest nur Messwerte des eigenen Rechners und sendet nichts nach außen. Die lokale IPv4-Adresse ist ein
Diagnose-Sensor (standardmäßig aus) und zeigt die Adresse des Rechners im Heimnetz. Jede Messung hat eine Frist (10 s); eine
hängende Messung (z. B. ein Netzlaufwerk) blockiert die anderen nicht und wird nicht mehrfach gestartet. Protokolliert wird
nur beim Wechsel (eine Warnung je ausfallender Messung, eine Meldung bei der Rückkehr), nicht bei jeder Abfrage.

## Entwicklung

```bash
make test                                   # CGO_ENABLED=0 go test ./...
make check SMARTHOME=/pfad/zu/smarthome     # baut und lässt den Kern das Paket prüfen (market pack)
make package SMARTHOME=/pfad/zu/smarthome   # dist/systemmonitor-<version>-<os>-<arch>.tar.gz
```

Lokal baut das Plugin gegen das SDK in einem Checkout von HomeSphere. Dafür eine `go.work` anlegen (sie ist nicht im Repo):

```
go 1.27

use .

replace github.com/Code-Sphere-Development/HomeSphere/sdk/go => /pfad/zu/HomeSphere/sdk/go
```

Die Messungen laufen hinter der kleinen Schnittstelle `source` (`source.go`); `gopsutil.go` ist ein dünner Adapter. Die Tests
benutzen eine Fälschung davon (Raten, Rundung, Ausschlüsse, Entprellen, Container-Erkennung mit Dateiattrappen, Namen, IDs)
und prüfen nie Werte des echten Rechners; ein Rauchtest stellt nur sicher, dass der echte Adapter auf dem laufenden System
antwortet.

## Release

1. Version in `plugin/plugin.yaml` erhöhen und committen.
2. Tag `v<version>` setzen und pushen (`git tag v0.1.0 && git push origin v0.1.0`).
3. Der Workflow `.github/workflows/release.yml` prüft, dass der Tag zur Version passt, baut den Kern (für `market pack`) aus dem
   öffentlichen HomeSphere-Repo, testet, paketiert für linux/amd64, linux/arm64 und darwin/arm64 und legt das GitHub-Release mit den
   Paketen an. Der Release baut gegen das SDK auf `main` von HomeSphere, nicht gegen den in `go.mod` festgehaltenen Stand.
4. HomeSphere erkennt das neue Release beim nächsten Abgleich; aktualisiert wird auf Klick.
