# CCU-ModbusClient

**Modbus-TCP-Client für CCU/OpenCCU** · Version 0.3.11

**⬇️ [Installationspaket 0.3.11 direkt herunterladen (26,9 MB)](https://raw.githubusercontent.com/WolfHenk/CCU-ModbusClient/v0.3.11/releases/CCU-ModbusClient-0.3.11-INSTALL.tar.gz)** · [Installationsanleitung](#installation-und-direktdownload)

Eigenständiges Add-on, das Modbus-TCP-Geräte (z. B. SPS, I/O-Module, Zähler) in eine
HomeMatic-Zentrale einbindet. Die eingestellte Software *CCU-Modbus* sowie deren Geräte, Daten
und Kennungen werden nicht übernommen.

| | |
|---|---|
| Version | 0.3.11 |
| Plattformen | Linux AMD64, ARM64, ARMv7 |
| Lizenz | [CCU-ModbusClient-Lizenz 1.1](LICENSE) – kostenlos, auch gewerblich |
| Sprache | Go 1.25.14, statisch gebaut |

---

## Was ist Modbus?

Modbus ist ein Kommunikationsprotokoll nach dem Client/Server-Prinzip. Gould-Modicon entwickelte es
1979 für seine speicherprogrammierbaren Steuerungen. Weil die Spezifikation offen zugänglich
ist, wurde Modbus in der Industrie zum De-facto-Standard. Die TCP/IP-Variante Modbus/TCP ist
seit 2007 Bestandteil der Feldbusnorm IEC 61158.

Heute ist Modbus weit verbreitet in Solaranlagen und Wechselrichtern, Klimaanlagen, Heizungen
und Wärmepumpen.

**Client und Server statt Master und Slave:** Andere Bussysteme sprechen von *Master* (der
steuernde Rechner) und *Slave* (die gesteuerte Baugruppe). Bei Modbus heißt die steuernde
Rechnereinheit **Client**, das angesprochene Gerät **Server**. Die CCU mit CCU-ModbusClient ist
also der Client; Wechselrichter, Wärmepumpe oder I/O-Modul sind die Server.

**CCU-ModbusClient ist damit ein Zusatz zur CCU, der ihr ermöglicht, Modbus-Server
anzusprechen, Daten von ihnen zu lesen und Daten an sie zu schreiben.**

Dabei wurde Wert darauf gelegt, dass in der CCU alles wie ein ganz normales Gerät aussieht:
Schaltaktoren, Kontakte und Messwerte erscheinen mit Kanälen und Datenpunkten wie bei
HomeMatic-Geräten und lassen sich in Programmen und Skripten wie gewohnt verwenden. Die Übersetzung in die Modbus-Sichtweise geschieht vollständig im
CCU-ModbusClient-System.

### Werte in CCU-Skripten lesen

Datenpunkte heißen wie bei anderen Schnittstellen `Schnittstelle.Geräteadresse:Kanal.Datenpunkt`:

```
var wert = dom.GetObject("CCU-ModbusClient.MBC284601F601:4.VALUE").Value();
```

- Die Geräteadresse (beginnt mit `MBC`) und die Kanalnummer stehen in der WebUI unter *Einstellungen → Geräte*.
- Der Datenpunktname hängt von der Art des Registers ab, z. B. `VALUE` (Zahl), `STATE` (binär), `LEVEL` (schreibbarer Sollwert), `ENERGY_COUNTER`, `POWER`, `TEMPERATURE` (gewählte Messgröße). Im Zweifel den Kanal in der WebUI unter *Status und Bedienung* öffnen.
- `dom.GetObject("Gerätename")` liefert das Gerät, nicht einen Wert; `DPByHssDP()` erwartet den Datenpunktnamen (z. B. `"VALUE"`) und muss auf dem Kanal aufgerufen werden.

---

## ⚠️ Wichtiger Sicherheitshinweis zu Schreibzugriffen

**Das Verändern von Modbus-Registern kann schädliche oder gefährliche Betriebszustände auslösen.**
Dies betrifft insbesondere Wechselrichter, Heizungsanlagen und Maschinensteuerungen:
Falsch gesetzte Werte können Geräte beschädigen, Schutzfunktionen beeinträchtigen
oder Personen gefährden.

Vor jedem Schreibzugriff sind die Herstellerunterlagen, die zulässigen Registeradressen,
Datentypen, Wertebereiche und die Auswirkungen auf die Anlage zu prüfen.
**Der Anwender trägt die Verantwortung für die von ihm vorgenommenen Einstellungen
und die daraus entstehenden Folgen.** Der Autor übernimmt für Schäden durch
unsachgemäße Verwendung oder Konfiguration keine Haftung, soweit gesetzlich zulässig.
CCU-ModbusClient ersetzt keine erforderlichen Sicherheitsfunktionen der angeschlossenen Geräte.

---

## Modbus-Begriffe einfach erklärt

Ein Modbus-Server stellt seine Daten in vier Bereichen bereit. Jeder Wert hat eine
**Adresse** (eine Nummer), über die der Client ihn anspricht.

| Begriff | Größe | Lesen | Schreiben | Vorstellung | Beispiel |
|---|---|:---:|:---:|---|---|
| **Coil** | 1 Bit (ein/aus) | ✅ | ✅ | Schalter, den man umlegen kann | Relaisausgang, Pumpe ein/aus |
| **Discrete Input** | 1 Bit (ein/aus) | ✅ | – | Kontrolllampe, die man nur ablesen kann | Türkontakt, Störmeldung |
| **Input Register** | 16 Bit (Zahl) | ✅ | – | Anzeige, die man nur ablesen kann | gemessene Temperatur, Leistung |
| **Holding Register** | 16 Bit (Zahl) | ✅ | ✅ | Einstellrad, das man ablesen und verstellen kann | Sollwert, Betriebsart |

Weitere Begriffe:

- **Unit-ID** – Nummer des Geräts hinter einer IP-Adresse. Meist 1; wichtig, wenn ein Gateway
  mehrere Geräte bedient.
- **Datentyp** – ein Register fasst 16 Bit, also Zahlen von 0 bis 65535 (`uint16`) oder
  −32768 bis 32767 (`int16`). Größere Zahlen und Kommazahlen (`int32`, `uint32`, `float32`)
  belegen zwei Register hintereinander.
- **Faktor und Offset** – viele Geräte liefern ganze Zahlen, z. B. `215` für 21,5 °C. Mit
  Faktor `0.1` rechnet CCU-ModbusClient daraus den richtigen Wert.
- **Byte- und Wortreihenfolge** – Hersteller legen die Teile einer Zahl unterschiedlich ab.
  Zeigt ein Wert Unsinn, hilft meist das Tauschen der Bytes oder der Worte (`byte_swap`,
  `word_swap`).
- **Abfrageintervall** – wie oft (in Sekunden) ein Wert vom Gerät gelesen wird.

Welche Adressen, Datentypen und Faktoren ein Gerät verwendet, steht in seiner
Modbus-Dokumentation (oft „Registerliste“ oder „Modbus-Map“ genannt).

---

## Lizenz in Kürze

- ✅ Private und gewerbliche Nutzung erlaubt
- ✅ Ändern und Weitergeben erlaubt – **nur kostenlos**, mit vollständigem Quellcode und unter
  denselben Bedingungen
- ✅ Arbeitsleistung (Installation, Einrichtung, Support) und Hardware dürfen berechnet werden
- ❌ Kein Entgelt für die Software selbst, auch kein Aufschlag auf Preise oder Stundensätze

Maßgeblich ist der vollständige Text in [LICENSE](LICENSE).
Rechte Dritter: [THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES) und [third_party/licenses](third_party/licenses).

---

## Änderungen in 0.3.11

- **Löschen in beide Richtungen.** Ein in der Add-on-Oberfläche gelöschtes Gerät wurde bisher nur aus der Konfiguration entfernt; in der CCU blieb es samt Kanälen stehen. Jetzt wird es nach dem Speichern beim nächsten Start des Dienstes auch aus der CCU entfernt.
- Umgekehrt löscht *Gerät löschen* in der CCU-WebUI (oder in DevConfig) ein CCU-ModbusClient-Gerät jetzt auch aus der Konfiguration des Add-ons; die Abfrage endet, und das Gerät wird beim nächsten Start nicht wieder angelegt. Der Dienst startet dazu einmal kurz neu. Die Optionen der CCU (Werkszustand, erzwingen, verzögert) spielen für Modbus-Geräte keine Rolle.
- Gelöscht wird nur auf ausdrücklichen Wunsch, nie wegen eines nicht erreichbaren Geräts oder eines Kommunikationsfehlers. Andere Geräte, ihre Adressen und Kanalnummern bleiben unverändert. Schlägt das Entfernen in der CCU fehl, wird es beim nächsten Start wiederholt (Liste `pending-ccu-delete.json` im Konfigurationsverzeichnis).
- Wurde ein Gerät in der CCU gelöscht, während die Add-on-Oberfläche noch offen war, lehnt das Speichern diesen veralteten Stand ab; Seite neu laden.
- Eine CCU-Geräteadresse gehört zu genau einem Gerät. Wird ein Gerät gelöscht und im selben Speichervorgang ein neues mit gleicher IP-Adresse/Hostname, Port und Unit-ID angelegt, lehnt das Speichern das ab: erst das Löschen speichern und den Dienst neu starten, dann neu anlegen. Solange die Adresse noch aus der CCU entfernt wird, gilt dasselbe.

### Servicemeldungen

Jedes Gerät meldet auf Kanal 0 neben UNREACH zwei eigene Servicemeldungen. Die WebUI kennt für sie keinen Text und zeigt „unbekannte Meldung (MAINTENANCE|…)“:

- `MODBUS_EXCEPTION`: Das Gerät hat eine Anfrage mit einer Modbus-Exception beantwortet.
- `MODBUS_ERROR`: 0 ohne Fehler, sonst oberes Byte = Funktionscode + 0x80, unteres Byte = Exception-Code. Beispiel: 33794 = 0x8402 → Funktion 04 (Input Register lesen), Code 02 *Illegal Data Address* (Register existiert im Gerät nicht).

## Änderungen in 0.3.10

- **Hostname statt IP-Adresse.** Ein Gerät kann jetzt auch mit Hostnamen (z. B. `wechselrichter.fritz.box`) angelegt werden; bisher scheiterte das Speichern. Der Name wird bei jedem Verbindungsaufbau neu aufgelöst. Die CCU-Geräteadresse wird aus dem Namen selbst gebildet, nicht aus der aufgelösten IP-Adresse; sie bleibt also gleich, wenn sich die IP-Adresse hinter dem Namen ändert. Erlaubt sind IPv4-Adressen und Hostnamen nach RFC 1123 (Buchstaben, Ziffern, Bindestrich). Bestehende Geräte mit IP-Adresse behalten ihre Adresse, Kanäle und Verknüpfungen unverändert.
- **Abbrechen ohne Pflichtfelder.** „Abbrechen“ und „×“ in den Dialogen „Gerät hinzufügen“ und „Register hinzufügen“ schließen jetzt auch bei leeren Pflichtfeldern.
- **Registerliste sortierbar.** Im Gerätedialog lassen sich die Register per Klick auf die Spaltenüberschrift nach Name, Typ, Adresse, Datentyp oder Intervall sortieren (erneuter Klick: absteigend, dritter Klick: gespeicherte Reihenfolge). Die Sortierung betrifft nur die Anzeige; gespeicherte Reihenfolge und CCU-Kanalnummern ändern sich nicht.
- **OpenCCU-DevConfig.** Die Seiten *Device List*, *Channel List*, *Service Messages* und *Maintenance* von `/tools/devconfig.cgi` zeigten für CCU-ModbusClient „Not running“, weil die Schnittstelle den Aufruf `listDevices(false)` mit Fehler beantwortete. Jetzt wird ein optionaler BOOL-Parameter angenommen; das Ergebnis ist unverändert (Geräte und Kanäle).
- README: Abschnitt [Werte in CCU-Skripten lesen](#werte-in-ccu-skripten-lesen).

## Änderungen in 0.3.9

- **Schnelle Abfrageintervalle.** Jedes Register kann jetzt auch alle 0,1 s, 0,25 s oder 0,5 s abgefragt werden; bisher waren ganze Sekunden ab 1 s möglich. Die WebUI bietet Voreinstellungen von 0,1 s bis 1 h und ein freies Feld in Millisekunden (100 ms bis 24 h).
- Gespeichert wird eindeutig: ganze Sekunden wie bisher nur als `poll_seconds`, andere Werte zusätzlich als `poll_ms` (z. B. `"poll_ms": 100, "poll_seconds": 1`). Bestehende Konfigurationen bleiben unverändert. Ein Downgrade auf 0.3.8 lädt solche Dateien weiterhin und fragt dann im aufgerundeten Sekundentakt ab. Widersprüchliche Paare (z. B. `poll_seconds` 2 mit `poll_ms` 100) werden abgelehnt.
- **Neuer Abfrageablauf.** Statt fest alle 250 ms zu prüfen, wartet der Client gezielt bis zum nächsten fälligen Register und fragt pro Durchgang eines ab. Schreibbefehle gehen vor und warten höchstens auf eine laufende Abfrage. Verpasste Takte (langsames Gerät) werden übersprungen statt nachgeholt; es entsteht kein Rückstau. Antwortet ein Gerät nicht (Zeitüberschreitung, Verbindung abgelehnt), wird dasselbe Register frühestens nach 1 s erneut versucht.
- **Schnellere Weitergabe an die CCU.** Werte wurden bisher höchstens alle 0,5 s an die CCU gemeldet; dieser Takt folgt jetzt dem schnellsten aktiven Register (0,1–0,5 s). Gemessen auf einer Test-CCU: 100-ms-Register im Mittel nach 0,12 s im CCU-Datenpunkt. Ohne Register unter 0,5 s bleibt alles wie in 0.3.8.
- Hinweis: Schnelles Abfragen erzeugt entsprechend mehr Modbus-Verkehr. Nur Register schnell stellen, bei denen es nötig ist, und prüfen, ob das Gerät die Rate verträgt.

## Änderungen in 0.3.8

- **Skalierte 64-Bit-Werte.** UINT64/INT64 mit Faktor oder Offset wurden als Zahl übertragen, der CCU aber als Text (STRING) angemeldet; die CCU konnte den Wert dadurch nicht oder als 0 anzeigen. Jetzt gilt eine Regel für Wert und Datentyp: ohne Skalierung exakter Text wie bisher, mit Skalierung Kommazahl (FLOAT). Bestehende unskalierte 64-Bit-Kanäle bleiben unverändert.
- **Weitere Abonnenten (z. B. CCU-Historian).** Bisher nahm die Schnittstelle nur die Anmeldung der CCU-Logikschicht (ReGa) an; ein CCU-Historian wurde mit „RPC method failed“ abgewiesen. Jetzt können sich bis zu vier weitere XML-RPC-Clients mit `init(URL, Name)` anmelden. Sie erhalten `newDevices`, den aktuellen Stand und danach jede Änderung. CCU und Abonnenten sind voneinander entkoppelt: Ein hängender oder abgeschalteter Abonnent bremst die CCU nicht (er wird nach zwei Minuten ohne Zustellung abgemeldet und meldet sich selbst neu an), eine volle CCU-Warteschlange hält keinen Abonnenten auf. Der Rückstau für die CCU ist auf 4096 Werte begrenzt; läuft er über, wird das protokolliert und die CCU bekommt danach den aktuellen Stand neu. Läuft der Puffer eines Abonnenten über, wird das protokolliert und danach der aktuelle Stand aller Werte neu gesendet; die Zwischenwerte dieser Zeit fehlen dann im Archiv. Rückrufadressen sind nur als IP-Adresse im eigenen Netz erlaubt (Loopback, 10.x, 172.16–31.x, 192.168.x, IPv6 fc00::/7), ohne Weiterleitungen. Das begrenzt, wohin der Daemon Rückrufe schickt, ist aber keine vollständige Absicherung: Adressen im eigenen Netz bleiben erreichbar. Die Schnittstelle lauscht weiterhin nur auf `127.0.0.1:18702` (Pfad `/RPC3`); ein Historian auf einem anderen Rechner braucht einen Tunnel (z. B. SSH). Historian als Add-on auf derselben CCU: `devices.deviceN.type=XMLRPC`, `address='127.0.0.1'`, `port=18702`, `path='/RPC3'`, `name` und `prefix` frei wählbar.
- **Einstellungsdialog:** Die WebUI-Seite „Einstellungen“ eines Client-Geräts oder -Kanals blieb leer, weil die Schnittstelle `getParamsetId` nicht kannte. Jetzt beantwortet; da die Kanäle keine einstellbaren Parameter haben, zeigt der Dialog keine Eingabefelder.
- Kommazahlen werden ohne Exponentschreibweise übertragen (bisher z. B. `1.234567e+06` ab einer Million, im XML-RPC-Format nicht zulässig).
- Genauigkeit: Skalierte 64-Bit-Werte werden als Kommazahl doppelter Genauigkeit gerechnet; Rohwerte über 2^53 (≈ 9·10^15) sind dabei auf etwa 15–16 Stellen gerundet. Wer den exakten Zählerstand braucht, lässt Faktor 1 und Offset 0.

## Änderungen in 0.3.7

- **Feste CCU-Kanalnummern.** Jedes Register behält seine Kanalnummer (`:n` des CCU-Geräts) dauerhaft. Hinzufügen, Löschen, Deaktivieren oder Umsortieren verschiebt keine anderen Kanäle mehr; ReGa-Programme und Verknüpfungen behalten ihre Bedeutung. Bisher wurden erst alle Binär-, dann alle Zahlenregister durchnummeriert, so dass ein neu hinzugefügtes Binärregister alle Zahlenkanäle verschob.
- Neue Register bekommen die nächste freie Nummer hinter allen bisher vergebenen; Nummern gelöschter Register werden nicht wiederverwendet. Deaktivierte Register lassen ihre Nummer frei.
- Bestehende Konfigurationen übernehmen beim Update genau die Nummerierung, die die CCU schon kennt.
- Nach einem Start wird der erste gültige Wert jedes Datenpunkts immer an die CCU gemeldet, auch wenn er dem Startwert (0 bzw. aus) entspricht. Bisher konnte die CCU dann einen veralteten Wert behalten.
- Reparatur nach einer Umnummerierung durch 0.3.6: `ccu-modbusclient-config adopt-channels /usr/local/etc/config/addons/ccu-modbusclient/config.json <ältere-config.json>` übernimmt die Kanalnummern aus einer älteren Kopie der Konfiguration.

## Änderungen in 0.3.6

- **Versionsanzeige unter Zusatzsoftware:** Die OpenCCU-Seite *Einstellungen →
  Systemsteuerung → Zusatzsoftware* zeigt jetzt auch für CCU-ModbusClient die
  verfügbare Version und die Schaltfläche **„Herunterladen“** wie bei anderen
  Add-ons. „Herunterladen“ liefert das Installationsarchiv der neuesten
  veröffentlichten Version. Die Abfrage installiert nichts.

## Änderungen in 0.3.5

- **Nur für Administratoren:** Konfigurationsseite, Konfigurationsschnittstelle
  und Aktualisierung des Add-ons nehmen nur noch Sitzungen von Administratoren an
  (Benutzerstufe Administrator, wie die OpenCCU-Seite *Zusatzsoftware*). Bisher
  genügte jede gültige WebUI-Sitzung, wenn die Adresse direkt aufgerufen wurde.

## Änderungen in 0.3.4

- **Aktualisierung direkt in der WebUI:** Die Versionsanzeige prüft beim
  Öffnen den aktuellen Stand im öffentlichen GitHub-Repository. Nur wenn
  eine neuere Version vorhanden ist, erscheinen deren Versionsnummer
  und die Schaltfläche **„Jetzt aktualisieren“**.
- **Ein-Knopf-Installation mit Sicherheitsprüfungen:** Erst nach ausdrücklicher
  Bestätigung lädt die CCU das zum öffentlichen Versions-Tag passende
  Installationsarchiv und die SHA-256-Prüfsumme über HTTPS. Vor dem Installieren
  werden Versionsnummer und Prüfsumme geprüft sowie die bestehende Konfiguration,
  Add-on-Dateien und Schnittstellenkonfiguration gesichert.
- **Fortschrittsanzeige:** Die WebUI zeigt Download, Prüfung, Sicherung und
  Installation an. Die vorhandenen Modbus-Geräte werden dabei nicht gelöscht.
  Ohne Internetzugang oder bei fehlgeschlagener Prüfung wird kein Update angeboten.
- **Wichtig:** Der Update-Button installiert ausschließlich eine neuere
  veröffentlichte Version aus dem fest hinterlegten Projekt-Repository.
  Das Update ersetzt keine Kontrolle sicherheitsrelevanter Anlagen.

## Änderungen in 0.3.3

- **OpenCCU-Komponentenüberwachung repariert:** Die XML-RPC-Schnittstelle
  beantwortet jetzt `system.listMethods` mit der tatsächlichen, sortierten
  Liste ihrer Methoden. Die WebUI erkennt damit den laufenden CCU-ModbusClient
  zuverlässig über `Interface.isPresent`, statt fälschlich eine ausgefallene
  Komponente zu melden.
- **Servicemeldungsabfrage:** `getServiceMessages` liefert eine leere Liste,
  da der Client derzeit keine Homematic-Servicemeldungen generiert.
- Keine Änderungen an Modbus-Geräteadressen, Schreibschutz, Konfiguration,
  vorhandenen CCU-Programmen oder Fremdgeräten.

## Änderungen in 0.3.2

- **Kanaltypen mit Beschriftung**: Zahlenwerte erscheinen in der CCU unter
  vorhandenen Kanaltypen, deren Datenpunkte in der WebUI beschriftet sind –
  ohne Änderung an OpenCCU-Dateien. Istwerte je Messgröße: allgemein
  „Eingangswert“, Temperatur, Rel. Luftfeuchte, Leistung, Energie-Zähler, Strom,
  Spannung, Frequenz. Sollwerte (Holding-Register mit Richtung Ausgang):
  „Ausgangspegel“ mit der eingestellten Einheit.
  Datenpunkte heißen jetzt z. B. `…:5.VALUE`, `.TEMPERATURE` oder `.LEVEL`
  statt `.VOLTAGE`/`.VALUE`. **Bestehende Geräte** übernimmt die CCU beim Update
  selbst mit den neuen Kanaltypen; Geräte- und Kanalnamen können dabei auf die
  Standardnamen zurückfallen. Programme und Skripte mit den alten
  Datenpunktnamen sind anzupassen.
- **Einheiten**: Sonderzeichen wie „°“ werden im ISO-8859-1-Zeichensatz der CCU
  übertragen und auch in Skripten korrekt geliefert (vorher „Â°C“ bzw. „&#xB0;C“).
- **Bereichsprüfung**: Sollwerte außerhalb des Datentyps werden abgelehnt statt
  auf den Grenzwert begrenzt; der Grund steht in der Fehlermeldung.
  Werte mit Faktor 0,1 (z. B. 45,3 °C) werden nicht mehr fälschlich abgewiesen.
- **Restlose Deinstallation**: Beim Entfernen über *Einstellungen →
  Systemsteuerung → Zusatzsoftware* löscht die CCU alle CCU-ModbusClient-Geräte
  samt Kanälen, Datenpunkten sowie Raum- und Gewerkzuordnungen und anschließend
  die Schnittstelle. Auch die Konfiguration (`config.json`) wird entfernt –
  vorher bei Bedarf sichern. Programme, die Datenpunkte der Geräte verwenden,
  bleiben bestehen und sind anzupassen. Gelingt das Löschen in der CCU nicht,
  bricht die Deinstallation ab, ohne etwas zu entfernen, und kann wiederholt
  werden.

**Vor jeder Deinstallation:** Die Geräte- und Kanalnamen, Datenpunktadressen
und die Datei `config.json` bei Bedarf sichern. Alle CCU-Programme, Direkt-
verknüpfungen und Skripte auf Verweise auf `CCU-ModbusClient`-Geräte bzw.
`MBC...`-Adressen prüfen und solche Verweise vorher entfernen oder ersetzen.
**Die Deinstallation löscht keine fremden Programme und repariert keine
verbleibenden Skriptreferenzen.** Ein vollständiger Rückbau des Add-ons ist
nicht gleichbedeutend mit einer automatischen Reparatur benutzereigener Logik.

## Änderungen in 0.3.1

- **XML-RPC `setValue`**: Schreibzugriffe der CCU auf schaltbare Coils und
  schreibbare Holding-Register gelangen jetzt über die tatsächlich registrierte
  XML-RPC-Schnittstelle `/RPC3` in die Modbus-Schreibwarteschlange.
- **XML-RPC `getValue`**: ReGa und CCU-Skripte können einzelne Werte gezielt
  abfragen. Zurückgegeben wird der letzte gültige Wert aus dem periodisch
  aktualisierten Wertecache; die Abfrage löst keinen zusätzlichen Modbus-Lesevorgang aus.
  Eingänge und 64-Bit-Zahlen bleiben lesbar (64 Bit als Dezimaltext).
- **Fehlertexte**: Abgelehnte Schreibversuche melden erkennbare Eingabefehler,
  unbekannte und schreibgeschützte Datenpunkte. Unbekannte interne Fehler werden
  weiterhin nicht preisgegeben.
- **Bedeutung eines erfolgreichen Schreibaufrufs**: Er bestätigt die Aufnahme
  in die Schreibwarteschlange, **nicht** schon die erfolgreiche Modbus-Quittung.
- Bewährte Geräteadressen und die getrennte Konfiguration des bisherigen
  CCU-Modbus bleiben unverändert.

---

## Projektstand

> **⚠️ Hinweis:** Bau und lokale Tests ersetzen keinen Installationstest auf einer echten
> OpenCCU. Verändern von Registern auf einer funktionierenden Anlage kann die Anlageneinstellungen ändern und zu Schäden führen

Quellcode, Tests, Dokumentation und Binaries für alle Plattformen liegen in diesem Repository
bzw. in den Release-Archiven.

---

## Quellcode

| Pfad | Inhalt |
|---|---|
| `cmd/` | Programme: Daemon `ccu-modbusclientd`, Werkzeug `ccu-modbusclient-config` |
| `internal/` | Programmbibliotheken und Tests |
| `packaging/` | WebUI, Skripte, Startdatei, Konfigurationsvorlage `examples/config.json` |
| `go.mod`, `go.sum` | Abhängigkeiten mit genauen Versionen |
| `Makefile`, `VERSION` | Bau und Versionsnummer |
| `third_party/licenses/` | Lizenztexte der Fremdbibliotheken |

---

## Bauen (Linux)

**Voraussetzungen:** Go 1.25.14, GNU make, Node.js, POSIX-Shell.

Im Projektverzeichnis, mit dem eigenen Pfad zum Go-Compiler:

```sh
make GO=/pfad/zur/go1.25.14/bin/go test      # Tests
make GO=/pfad/zur/go1.25.14/bin/go build     # Binaries
make GO=/pfad/zur/go1.25.14/bin/go package   # Installations- und Quellarchiv
```

- `make build` erzeugt Daemon und Konfigurationswerkzeug für AMD64, ARM64 und ARMv7
  (`CGO_ENABLED=0`, `-trimpath`).
- `make package` prüft die Quellen und erstellt beide Archive.
- Kontrolle: `ccu-modbusclientd -version` und `ccu-modbusclient-config -version` melden `0.3.11`.

---

## Pakete

| Archiv | Inhalt |
|---|---|
| `CCU-ModbusClient-0.3.11-INSTALL.tar.gz` | Binaries, WebUI, Skripte, Konfigurationsvorlage, README, Lizenzen, kompletter Quellcode unter `source/` |
| `CCU-ModbusClient-0.3.11-SOURCE.tar.gz` | Quellcode mit Bauanleitung und Lizenztexten |

Fertige Archive liegen unter `releases/`, selbst gebaute unter `build/`.

---

## Installation und Direktdownload

**[CCU-ModbusClient 0.3.11 – Installationspaket direkt herunterladen (25,6 MiB)](https://raw.githubusercontent.com/WolfHenk/CCU-ModbusClient/v0.3.11/releases/CCU-ModbusClient-0.3.11-INSTALL.tar.gz)**

Diese Datei heißt **`CCU-ModbusClient-0.3.11-INSTALL.tar.gz`** und ist **26.895.649 Byte** groß.
Nur dieses Archiv bei *Einstellungen → Systemsteuerung → Zusatzsoftware* auf der CCU zur Installation auswählen. Das deutlich kleinere Archiv **`CCU-ModbusClient-0.3.11-SOURCE.tar.gz`** (187.816 Byte) enthält ausschließlich den Quellcode und ist **kein Installationspaket**.

SHA-256 des richtigen Installationsarchivs:

```text
7ce9382528c82c633aabcc218d1cef8eb20ae62cac3d72363f0d84a470268d30
```

**Fehler 102 beim Installieren:** Die CCU konnte das übertragene Archiv nicht entpacken. Kontrollieren, ob wirklich das vollständige Installationspaket (und keine HTML-Seite, das kleine Quellcodearchiv oder ein abgebrochener Download) vorliegt. Als weitere Ursache kommt unzureichender freier Speicherplatz auf der CCU infrage. Nicht wiederholt dieselbe fehlerhafte Datei hochladen.

Das GitHub-Unterverzeichnis `releases/` ist derzeit **kein** GitHub-Release mit Download-Assets. Der oben stehende Link führt deshalb unmittelbar zur richtigen Datei; der Umweg über die GitHub-Dateiansicht entfällt.

---

## Marken

Modbus ist eine Marke der jeweiligen Rechteinhaber. HomeMatic, CCU und OpenCCU sind Marken bzw.
Bezeichnungen ihrer jeweiligen Inhaber. Dieses Projekt ist von ihnen weder zertifiziert noch
unterstützt.

---

© 2026 Wolfram Henkel
