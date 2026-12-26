# Erster Tag mit einem neuen Kartenterminal: Einrichtung und Testblatt

Für das Geschäft, etwa 45 Minuten. Englisch: [first-day.md](first-day.md). Geschrieben für ein mobiles Android-Terminal mit ZVT über WLAN neben einer
Android-Kasse. Bei anderen ZVT-Terminals ist der Ablauf gleich, nur die Menünamen sind anders. Das Plugin wurde bisher nur mit Simulatoren getestet. Eine
Zertifizierung oder Zulassung wird nicht behauptet. **Nur der Inhaber benutzt eine echte Karte.** Jede Zahlung hier ist echtes Geld, bis sie storniert ist.
Machen Sie das, bevor das Geschäft mit dieser Kasse verkauft: Jeder Testverkauf wird wie jeder andere Verkauf aufgezeichnet.

**Bereitlegen:** das geladene und vom Anbieter freigeschaltete Terminal, die Menü-PIN, das ZVT-Passwort (falls es eines gibt), eine Papierrolle, den Zugang zum Router, eine Karte, dieses Blatt.

## 1. Netzwerk (10 Min.)

1. Terminal und Kasse in dasselbe WLAN des Geschäfts (nicht Gäste-WLAN, nicht Mobilfunk).
2. Terminal: IP-Adresse in den Netzwerkeinstellungen ablesen. Router: diese Adresse für das Terminal reservieren, damit sie morgen noch gleich ist.
3. Im Terminal das Menü für die Verbindung zur Kasse öffnen (oft „Kasse“ > „ZVT-Einstellungen“): ZVT über Netzwerk einschalten. **Den TCP-Port ablesen.** Üblich sind 20007 und 20011.
4. Das Terminal auf der Zahlungsanzeige stehen lassen. Trinkgeldfunktion vorerst aus.

## 2. Kasse (5 Min.)

Einstellungen > Plugins > ZVT Card Terminal: Adresse, Port und Name eintragen. Das Passwort nur, wenn das Terminal eines hat. „Kartenbelege an der Kasse drucken“ aus. Speichern.

## 3. Tests: der Reihe nach, und aufschreiben, was Sie sehen

Beim ersten Ergebnis mit **STOPP** aufhören und uns anrufen. Nie eine Zahlung wiederholen, solange die Kasse sagt, dass sie nicht bestätigt ist.

| Nr. | Tun | Erwartet | Ergebnis, Uhrzeit, Belegnr. |
|---|---|---|---|
| 1 | Für 0,01 verkaufen. (Lehnt das Terminal den kleinen Betrag ab: 1,00.) | Das Terminal zeigt denselben Betrag. Kasse: bezahlt. Das Terminal druckt. | |
| 2 | Verkauf 1 an der Kasse erstatten. | Das Terminal verlangt die Karte, die Kasse zeigt die Erstattung. Lehnt das Terminal Gutschriften ab: Text aufschreiben und am Terminal stornieren. | |
| 3 | Für 1,00 verkaufen, am Terminal abbrechen. | Kasse: abgebrochen, nichts belastet, der Warenkorb ist noch da. | |
| 4 | Noch einmal bezahlen, an der Kasse auf „Abbrechen“ tippen. | Das Terminal hört auf, der Warenkorb ist noch da. | |
| 5 | Anzeige des Terminals 6 Minuten aus lassen, dann bezahlen. | Das Terminal wacht auf und zeigt den Betrag. Wenn nicht: von Hand wecken, noch einmal bezahlen, aufschreiben. | |
| 6 | Zwei Zahlungen über 1,00 direkt nacheinander. | Beide bezahlt, zwei Belege. | |
| 7 | Terminal ausschalten, dann bezahlen. | Kasse: Terminal nicht verbunden, nichts belastet. | |
| 8 | **Netzwerk trennen.** 1,00 starten. Wenn das Terminal die Karte verlangt, das WLAN **der Kasse** ausschalten, dann die Karte an das Terminal halten. | Kasse: Die Karte wurde vielleicht belastet, keine weitere Zahlung annehmen. Sie darf **nicht** „abgelehnt“ oder „bezahlt“ sagen. (Sonst STOPP.) | |
| 9 | WLAN einschalten. Im Beleg oder Journal des Terminals nachsehen: Wurde die Zahlung gemacht oder vom Terminal zurückgenommen? | Aufschreiben, was davon und nach wie vielen Sekunden. Ein Manager schließt sie mit dieser Antwort an der Kasse ab. | |
| 10 | Kassenschnitt am Terminal. Die Summe mit der Kartensumme der Kasse vergleichen. | Gleich. | |
| 11 | Am nächsten Morgen: beide einschalten, nichts verstellen, 0,01 bezahlen. | Bezahlt. Wenn nicht: Hat sich die Adresse des Terminals geändert? | |

Danach jede noch offene Testzahlung stornieren oder erstatten und im Journal des Terminals prüfen.

**Außerdem aufschreiben:** Modell und Softwarestand des Terminals, Terminal-ID (TID), IP-Adresse, Port, Anbieter, ob die Belegnummern nach dem Kassenschnitt wieder bei 1 anfangen
(das muss bekannt sein, bevor die Kasse selbst stornieren darf), Fotos von Fehlertexten. Nie eine Karte oder eine ganze Kartennummer fotografieren.

## Wenn keine Verbindung zustande kommt

| Die Kasse sagt | Prüfen |
|---|---|
| Terminal nicht verbunden | Terminal an? Dasselbe WLAN? Adresse und Port genau wie am Terminal? Trennt der Router die WLAN-Geräte voneinander („Client-Isolation“, Gäste-WLAN)? |
| Belegt | Eine andere Kasse oder eine Person benutzt das Terminal. Dort beenden, eine halbe Minute warten. |
| Der Zahlungsdienst hat die Verbindung dieser Kasse abgelehnt | ZVT-Passwort. |

Mehr (Englisch): [troubleshooting.md](troubleshooting.md), der lange technische Test: [real-terminal-test-plan.md](real-terminal-test-plan.md).
