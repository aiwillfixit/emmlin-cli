# Änderungsprotokoll (Changelog)

**Sprache:** Deutsch · [English](CHANGELOG.md)

Release-Notes für den Open-Source-Agenten **`emmlin-cli`** sowie die **[Emmlin Web-App](https://app.emmlin.com/)** (`app.emmlin.com`).

---

## Web-App `v0.3.22 – v0.3.23` — 28.12.2026

### FIFO-Freibetrags-Optimierer v2, Junior-Steuer-Isolation & kinderfreundliche Erklärungen

**Web-App (`v0.3.22 – v0.3.23`)**
- **FIFO-Freibetrags-Optimierer v2:** berücksichtigt Live-Bid/Ask-Spreads, doppelte Ordergebühren (Verkauf + Rückkauf), die **Vorabpauschale-2026-Stundung** bei thesaurierenden ETFs sowie optional auswählbare Verlusttöpfe (mit Hinweis auf `Profil → Steuern` in Scalable). Verlustpositionen werden konsequent ausgeschlossen, und pro Position erscheint ein **empfohlener Limit-Rückkaufspreis** (inkl. XETRA-Zeiten- & BFH-Hinweis).
- **Junior-Depots & NV-Bescheinigung:** strikte Steuer-Isolation — Junior-Depots erben niemals mehr den Rest-Freibetrag oder die Kirchensteuer der Eltern (Kinder-Standard `1.000 €` in DE, `0 %` Kirchensteuer). Tarif-Check (`FREE vs. PRIME+`), Wealth/Retirement und bei aktiver NV-Bescheinigung auch Vorabpauschale/Freibetrags-Optimierer werden sauber ausgeblendet.
- **Kinderfreundliche Tooltips (`?`):** leicht verständliche Erklärungen für Depotwert, Gewinn/Verlust, Gebühren, Steuersatz, Kinder-Freibetrag, 30-%-ETF-Teilfreistellung, NV-Bescheinigung und Watchlist in Junior-Depots sowie in der `/shared`-Leseansicht.
- **Komma-Eingaben & Was-ist-neu-Modal:** einheitliche deutsche Dezimaleingabe mit Komma (`,`) in allen Betragsfeldern, In-App-„Was ist neu“-Dialog mit Schritt-für-Schritt-Anleitungen sowie korrigierter Sync-Zeitstempel nach manuellem Sync.

#### So prüfst du Freibetrag & Verlusttöpfe vor dem Jahresende
1. In der **Scalable-App** unter **Profil → Steuern** deinen aktuellen Rest-Freistellungsauftrag und ggf. gefüllte Verlusttöpfe nachsehen.
2. In Emmlin **Steuer & Gebühren → Simulator** öffnen, den Restbetrag (mit Komma, z. B. `439,91`) eintragen und auf **„Optimal berechnen“** klicken (stehen Verlusttöpfe auf `0,00 €`, Haken einfach draußen lassen).
3. Vor dem Rückkauf zuerst die Verkaufsausführung abwarten und am besten zu XETRA-Zeiten (`09:00–17:30`) per Limit-Order zurückkaufen.

---

## CLI `v0.5.0` · Web-App `v0.3.21` — 27.12.2026

### Multi-Portfolio, Scalable Junior-Depots & private Read-Only-Freigabelinks

**CLI (`emmlin-cli v0.5.0`)**
- Multi-Portfolio- & Scalable-Junior-Depot-Support über `emmlin portfolio add <ID> [--label "Junior 1"] [--kind junior|broker]`, `list` und `remove <ID_OR_LABEL>`.
- Die rohe Scalable-`portfolioId` bleibt strikt lokal in `~/.config/emmlin/config.yaml` (`0600`) und wird vor dem Sync auf deinem Gerät per SHA-256 gehasht.
- Best-Effort-Sync über das Hauptdepot und alle weiteren Depots inklusive Deduplizierung gemeinsamer Kursdaten & Performance-Matrizen.

**Web-App (`v0.3.21`)**
- **Depot-Umschalter** in Sidebar und Mobile-Header (erscheint automatisch, sobald mehr als ein Depot vorhanden ist) mit `Junior`- und `NV · 0 % Steuer`-Badges.
- **Depots & Junior-Konten** in den Einstellungen: umbenennen, Typ `Junior` / `Broker` wählen, **NV-Bescheinigung (0 % Kapitalertragsteuer)** aktivieren, eigenen Rest-Freibetrag je Depot hinterlegen und den lokalen CLI-Befehl direkt im Browser generieren (rohe `portfolioId` wird niemals an den Server gesendet).
- **Privater Lesezugang für Kinder & Familie:** offline erzeugter QR-Code + Link mit optionaler **4–8-stelliger PIN**, Ablaufzeit (`Unbegrenzt`, `30/90 Tage`, `1 Jahr`) und Option zum Ausblenden der Steuer-/Verkaufsrechner. Läuft über ein isoliertes `HttpOnly`-Cookie, speichert **keinerlei Kinderdaten**, ist über **„QR / Link“** jederzeit erneut abrufbar und mit einem Klick widerrufbar.
- Zusatz- und Junior-Depots sind strikt von öffentlichen Community-Leaderboards ausgeschlossen.

#### So fügst du ein Kinderdepot / Zweitdepot hinzu
1. CLI auf `v0.5.0` aktualisieren:
   ```bash
   emmlin update
   ```
2. In der **Scalable-Web-App** einloggen, oben ins **Junior-Depot** (oder Zweitdepot) wechseln und die `portfolioId` aus der Adresszeile kopieren (Beispiel: `…?portfolioId=AbCdEf1234567890GhIjKl` → nur `AbCdEf1234567890GhIjKl`).
3. Lokal hinzufügen (oder den Befehlsgenerator unter **Einstellungen → Depots & Junior-Konten** nutzen) und synchronisieren:
   ```bash
   emmlin portfolio add <PORTFOLIO_ID> --label "Junior 1" --kind junior
   emmlin sync
   ```
4. Seite neu laden: Oben in der Sidebar erscheint jetzt der **Depot-Umschalter**. Optional unter **Einstellungen → Depots & Junior-Konten** die **NV-Bescheinigung (0 % Steuer)** aktivieren.

#### So richtest du den Kinder-Lesezugang ein (QR-Code + PIN)
1. Unter **Einstellungen → Depots & Junior-Konten** beim Junior-Depot auf **„Lesezugang (QR-Code / Link)“** klicken.
2. Optional Bezeichnung, **4–8-stellige PIN** und Ablaufzeit setzen; **„Steuer- & Verkaufsrechner ausblenden“** bleibt für eine übersichtliche Kinder-Ansicht standardmäßig aktiv.
3. Auf **„QR-Code & Link erstellen“** klicken und den QR-Code auf dem Kinder-Handy oder Tablet scannen. Es werden keinerlei Daten des Kindes gespeichert; der Link kann jederzeit über **„QR / Link“** erneut angezeigt oder mit einem Klick gesperrt werden.

---

## CLI `v0.4.0` · Web-App `v0.3.19 – v0.3.20` — 19.12. bis 27.12.2026

### `scalable-cli v1.5.1`, Altersvorsorge (Retirement), YTD-Werte & ganze Stücke

**CLI (`emmlin-cli v0.4.0`)**
- Unterstützung für `scalable-cli v1.5.1`: `sc retirement overview`, `sc broker holdings --include-year-to-date` sowie sauberes Handling von `backend_graphql_error`.
- OS-weites Single-Instance-Lock für `emmlin serve`, damit pro Config-Ordner nur ein einziger Hintergrund-Daemon laufen kann.
- Homebrew-Upgrade-Hinweis korrigiert (`brew upgrade scalablecapital/tap/scalable-cli`).

**Web-App (`v0.3.19 – v0.3.20`)**
- **Scalable-Retirement-Karte** auf der Übersicht (Gesamtwert, investiertes Kapital, Cash, YTD-/MAX-Rendite, Entnahmephase).
- **YTD-Badges** bei Positionen im Depot und im Positions-Drawer sowie Stale-Hinweis, wenn Kurse älter als 96 Stunden sind.
- **Ganze-Stücke-Regel bei Teilverkäufen** im Steuer-Simulator & FIFO-Drawer (Bruchstücke nur beim 100-%-Gesamtverkauf).
- **FIFO-Übernahme über ISIN-Tausch** (z. B. Linde): übernimmt ursprüngliche Kauftranchen statt eines falschen „Depotübertrag“-Hinweises und zeigt eine Tausch-Info an.

#### So aktivierst du Retirement & YTD-Daten
```bash
emmlin update
brew upgrade scalablecapital/tap/scalable-cli   # macOS (unter Linux/Windows aktuelles Release laden)
emmlin sync
```

---

## CLI `v0.3.0` · Web-App `v0.3.16 – v0.3.18` — 07.12. bis 18.12.2026

### `scalable-cli v1.4.0`, Windows-Support, Bid/Ask-Spreads & Wealth-Übersicht

**CLI (`emmlin-cli v0.3.0`)**
- Unterstützung für `scalable-cli v1.4.0`: **Windows-Support** (`install.ps1` + automatische `scalable-cli.exe`-Erkennung), Batch-Quotes (Bid/Ask/Spread), Scalable Wealth, Performance-Matrizen und `refresh_retryable`-Handling.
- Lokales `sc capabilities`-Gating sowie automatische Update-Hinweise für `scalable-cli`.
- Direkte Meldung abgelaufener `sc`-Sessions und lokaler Sync-Cooldowns, damit der Sync-Button im Browser nicht mehr hängen bleibt.

**Web-App (`v0.3.16 – v0.3.18`)**
- **Bid/Ask- & Spread-Anzeige** im Depot und in der Watchlist (inkl. Hover-Details und Hinweis bei veralteten Kursen).
- **Scalable-Wealth-Karte** sowie **Performance-Matrix** (Jahr/Quartal/Monat) im Positions-Drawer.
- Cent-genaue Eingabe beim Rest-Freibetrag und klare Sync-/Session-Fehlermeldungen.

#### Aktualisieren
```bash
emmlin update
brew upgrade scalablecapital/tap/scalable-cli   # macOS
```

---

## CLI `v0.2.x` · Web-App `v0.3.6 – v0.3.15` — 02.12. bis 07.12.2026

### Exakter FIFO-Freibetrags-Optimierer, XETRA-ISIN-Katalog & DSGVO-Steuerung

**CLI (`emmlin-cli v0.2.1 – v0.2.3`)**
- Automatische `sc`-Suche in gängigen Installationspfaden, Token-Pre-Flight-Check, 5-Min.-Update-TTL bei `status`/`version` und kompakte `~`-Pfade in der Ausgabe.

**Web-App (`v0.3.6 – v0.3.15`)**
- **Exakter FIFO-Freibetrags-Optimierer** mit Direkt-Speichern und Hinweis, den genauen Restwert in der Scalable-App zu prüfen (**Steuer → Simulator**).
- **Freibetrags-Fortschritt** auf der Startseite inkl. Q4-Jahresend-Hinweis für steuerfreie Teilverkäufe.
- Lokaler **XETRA-ISIN-Katalog** (~3.300 Aktien & ETFs) für sofortige Autovervollständigung + On-Demand-Abruf über deine Live-CLI mit Lade-Spinner.
- **Depotwert-Chart inkl. Dividenden**, bereinigte Kurs-Charts (ohne statische Volumenbalken) und **automatische DSGVO-Löschung bei Inaktivität** (3, 6, 12 oder 24 Monate).

#### Live-Modus für On-Demand-Charts & Browser-Sync-Button aktivieren
```bash
emmlin autostart install --live
```
