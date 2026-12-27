# Erster Tag mit einem neuen Kartenterminal: Einrichtung und Testblatt

Für das Geschäft, etwa 45 Minuten. Englisch: [first-day.md](first-day.md). Geschrieben für ein mobiles Android-Terminal mit ZVT über WLAN neben einer
Android-Kasse. Bei anderen ZVT-Terminals ist der Ablauf gleich, nur die Menünamen sind anders. Das Plugin wurde bisher nur mit Simulatoren getestet. Eine
Zertifizierung oder Zulassung wird nicht behauptet. **Nur der Inhaber benutzt eine echte Karte.** Jede Zahlung hier ist echtes Geld, bis sie storniert ist.
Machen Sie das, bevor das Geschäft mit dieser Kasse verkauft: Jeder Testverkauf wird wie jeder andere Verkauf aufgezeichnet.

**Bereitlegen:** das geladene und vom Anbieter freigeschaltete Terminal, die Menü-PIN, das ZVT-Passwort (falls es eines gibt), eine Papierrolle, den Zugang zum Router, eine Karte, dieses Blatt.

Für jeden Tag danach: die einseitige [Karte für das Personal](staff-card.de.md).

## 0. Vor dem Tag (Kasse, 10 Min., noch ohne Terminal)

- [ ] Kasse ab Version 0.46.0 (die Version steht in den Einstellungen).
- [ ] Plugins > Plugin-Store öffnen (englisch: Open Plugin Store) > **ZVT Card Terminal**, ab Version 0.2.3: herunterladen (Download), dann installieren (Install).
- [ ] Plan B: Einstellungen > Zahlungen > Kartenleser (Card readers) > **Eigenes Terminal hinzufügen** (Add your own terminal), Name zum Beispiel „Terminal von Hand“. Das Personal benutzt es, wenn die
      Verbindung zwischen Kasse und Terminal ausfällt.
- [ ] Vom Anbieter schriftlich: Terminal-ID (TID), Port für die Kassenverbindung (ZVT), ZVT-Passwort, Menü-PINs, Hotline, und ob Storno und Gutschrift erlaubt sind.
- [ ] Automatischer Kassenschnitt des Anbieters: aus, oder die Uhrzeit ist bekannt. Er darf nicht während der Öffnungszeit laufen.
- [ ] Diagnosemodus (Diagnostic mode): Wir geben Ihnen einen Code. Kurz vor den Tests in den Einstellungen unter Diagnosemodus eingeben, damit wir den technischen Teil sehen.
- [ ] Die Karte für das Personal ist gedruckt, die Telefonnummern sind eingetragen.

## 1. Netzwerk (10 Min.)

1. Terminal und Kasse in dasselbe WLAN des Geschäfts (nicht Gäste-WLAN, nicht Mobilfunk).
2. Terminal: IP-Adresse in den Netzwerkeinstellungen ablesen. Router: diese Adresse für das Terminal reservieren, damit sie morgen noch gleich ist.
3. Im Terminal das Menü für die Verbindung zur Kasse öffnen (oft „Kasse“ > „ZVT-Einstellungen“): ZVT über Netzwerk einschalten. **Den TCP-Port ablesen.** Üblich sind 20007 und 20011.
4. Das Terminal auf der Zahlungsanzeige stehen lassen. Trinkgeldfunktion vorerst aus.

## 2. Kasse (5 Min.)

Plugins > ZVT Card Terminal > **Einstellungen** (Settings): Adresse, Port und Name eintragen. Das Passwort nur, wenn das Terminal eines hat. „Kartenbelege an der Kasse drucken“ aus. Speichern.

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
| 9a | **Von selbst zurückgenommen.** Für 2,00 mit geteilter Zahlung (englisch: Split) verkaufen: 1,00 mit Karte, bezahlt; dann die zweiten 1,00 mit Karte am Terminal abbrechen. | Das Terminal nimmt die ersten 1,00 von selbst zurück (Beleg: Storno). Meldet die Kasse eine nicht bestätigte Zahlung: beide Belege aufheben und ihre Beleg- und Trace-Nummern aufschreiben. | |
| 9b | Am Terminal die erste Zahlung aus 9a mit ihrer Belegnummer noch einmal stornieren. | Das Terminal lehnt ab, weil sie schon storniert ist. Text und Code aufschreiben. (Nimmt es das Storno an: STOPP, uns anrufen.) | |
| 10 | Kassenschnitt am Terminal. Die Summe mit der Kartensumme der Kasse vergleichen. | Gleich. | |
| 11 | Am nächsten Morgen: beide einschalten, nichts verstellen, 0,01 bezahlen. | Bezahlt. Wenn nicht: Hat sich die Adresse des Terminals geändert? | |

Danach jede noch offene Testzahlung stornieren oder erstatten und im Journal des Terminals prüfen.
**Nie beides:** Eine Zahlung, die am Terminal storniert wurde, darf an der Kasse nicht noch einmal auf die Karte oder bar erstattet werden. Ihre Belegnummer für uns aufschreiben.

**Außerdem aufschreiben:** Modell und Softwarestand des Terminals, Terminal-ID (TID), IP-Adresse, Port, Anbieter, ob die Belegnummern nach dem Kassenschnitt wieder bei 1 anfangen
(das muss bekannt sein, bevor die Kasse selbst stornieren darf), Fotos von Fehlertexten. Nie eine Karte oder eine ganze Kartennummer fotografieren.

## 4. Kann das Geschäft starten?

| Ergebnis | Entscheidung |
|---|---|
| Nr. 1, 3, 4, 6, 7, 8, 9 und 10 wie erwartet | **Ja**, starten. Nr. 11 folgt am nächsten Morgen vor dem Öffnen. |
| Nr. 2: Das Terminal lehnt Gutschriften ab, aber ein Storno am Terminal geht | Ja. Erstattungen werden am Terminal gemacht, und wir bekommen jedes Mal Bescheid. |
| Nr. 5: Das Terminal wacht nicht von selbst auf | Ja. Das Personal weckt es vor jeder Zahlung. |
| Nr. 9a oder 9b nicht wie erwartet | Ja, aber keine geteilte Zahlung mit zwei Karten, bis wir geantwortet haben. |
| Irgendein **STOPP**, ein abweichender Betrag, zwei Belastungen für eine Zahlung oder eine ganze Kartennummer auf einem Beleg | **Nein.** Das Terminal von Hand benutzen (Plan B auf der Karte für das Personal) und uns anrufen. |
| Nr. 11: am Morgen keine Verbindung | Mit Plan B starten. Die Adresse des Terminals prüfen, dann uns anrufen. |

**Am selben Tag an uns schicken:** dieses Blatt ausgefüllt (ein Foto reicht); Fotos der Belege von Nr. 1, 2, 8, 9a und 9b und vom Kassenschnitt; und im Menü der Kasse **Problem melden** (Report an issue)
mit dem Text „Kartenterminal Test“, damit wir den technischen Teil bekommen. Belege dürfen die letzten vier Ziffern einer Karte zeigen, nie mehr.

## Wenn eine Erstattung nicht bestätigt ist oder die Kasse sie nicht noch einmal sendet

Die Kasse sagt, dass die Erstattung nicht bestätigt ist, oder: „Diese Erstattung wurde nicht gesendet. Eine frühere Erstattung dieses Verkaufs wurde nie bestätigt“
(englisch: "This refund was not sent. An earlier refund of this sale was never confirmed"). Die zweite Meldung kommt auch, nachdem ein Manager eingetragen hat, dass nichts
erstattet wurde: Diese Version des Plugins zählt die unklare Erstattung weiter mit und lehnt eine neue ab.
Diese Schritte brauchen die Kasse ab Version 0.46.0 (die Version steht in den Einstellungen). Bei einer älteren Kasse sofort weiter mit Schritt 7.
**Wurde eine Zahlung am Terminal von Hand storniert, erstatten Sie sie nie an der Kasse**, weder auf die Karte noch bar: Der Kunde bekäme sein Geld doppelt. Nur Schritt 6 zeichnet sie auf.
**Ist hier irgendetwas unklar, weiter mit Schritt 7. Ein Kunde, der wartet, ist besser als ein Kunde, der sein Geld doppelt bekommt.**

1. **Kein Bargeld auszahlen und keine andere Erstattung beginnen.** Meldet die Kasse „nicht bestätigt“: auf demselben Bildschirm, ohne etwas zu ändern, **einmal** noch auf „Erstatten“
   (englisch: Refund) tippen. Nur dann, wenn vorher noch niemand ein zweites Mal getippt hat und niemand zu dieser Zahlung etwas von Hand am Terminal gemacht hat.
   **Danach nie wieder tippen: Das kann eine neue Erstattung am Terminal starten.** Meldet die Kasse jetzt „erstattet“, sind Sie fertig. Verlangt das Terminal nach diesem Tippen die Karte,
   ist es diese Erstattung: dort zu Ende führen. Dann weiter mit Schritt 2.
2. Auf die Anzeige des Terminals sehen. Verlangt es noch die Karte oder arbeitet es noch, kann die Erstattung noch durchgehen: dort beenden oder abbrechen. Warten, bis das Terminal
   seine normale Anzeige zeigt, und danach noch eine Minute.
3. Im Journal des Terminals **und** auf seinen Belegen suchen: ein Storno zur Belegnummer dieser Zahlung und jede Gutschrift über diesen Betrag seit der Zahlung.
   **Die Uhrzeit spielt keine Rolle**: Jemand kann es früher oder später von Hand gemacht haben. Nach einem Kassenschnitt kann das Journal leer sein, das beweist nichts: die Belege und den
   Bericht des Kassenschnitts benutzen.
   - Es gibt so einen Vorgang, und er gehört sicher zu dieser Zahlung: weiter mit Schritt 6.
   - Es gibt einen, den Sie nicht erklären können, das Terminal hat ihn danach selbst zurückgenommen, oder die Belege zeigen es nicht klar: weiter mit Schritt 7.
   - Es gibt sicher keinen: weiter.
4. Diesen Verkauf an **jeder** Kasse ansehen: Wurde er schon zurückgegeben, auch bar? Wenn ja, weiter mit Schritt 7.
5. Die Erstattung **einmal** am Terminal machen, genau über den Betrag, den die Kasse erstatten sollte. Die ganze Zahlung, am selben Tag und vor dem Kassenschnitt des Terminals: Storno mit
   der Belegnummer der Zahlung. In allen anderen Fällen: Gutschrift mit der Karte des Kunden. Den Beleg aufheben. Lehnt das Terminal ab, weiter mit Schritt 7.
   **Ab hier für diesen Verkauf nie wieder auf „Erstatten“ tippen, auf keinem Bildschirm und an keiner Kasse, auch wenn der Text der Kasse es sagt.** Dieselbe Person macht mit einem Manager
   sofort mit Schritt 6 weiter.
6. Ein Manager öffnet an derselben Kasse Einstellungen > Zahlungen > **Zahlungen mit Handlungsbedarf** (englisch: Payments needing attention) und trägt ein, wie viel das Terminal jetzt
   für diese Zahlung insgesamt als erstattet zeigt. Eine stornierte Zahlung zählt mit ihrem ganzen Betrag. Wurde vorher schon 0 eingetragen: am Ende dieser Liste
   **Von einem Manager entschiedene Erstattungen** (englisch: Refunds a manager decided) öffnen und dort die neue Summe eintragen.
   Die Kasse zeichnet die Rückgabe dann auf und sendet nichts an das Terminal.
7. Nichts erstatten und nichts eintragen. Meldungen, Uhrzeiten und Belegnummer aufschreiben, die Belege aufheben und uns anrufen.

## Wenn keine Verbindung zustande kommt

| Die Kasse sagt | Prüfen |
|---|---|
| Terminal nicht verbunden | Terminal an? Dasselbe WLAN? Adresse und Port genau wie am Terminal? Trennt der Router die WLAN-Geräte voneinander („Client-Isolation“, Gäste-WLAN)? |
| Belegt | Eine andere Kasse oder eine Person benutzt das Terminal. Dort beenden, eine halbe Minute warten. |
| Der Zahlungsdienst hat die Verbindung dieser Kasse abgelehnt | ZVT-Passwort. |

Mehr (Englisch): [troubleshooting.md](troubleshooting.md), der lange technische Test: [real-terminal-test-plan.md](real-terminal-test-plan.md).
