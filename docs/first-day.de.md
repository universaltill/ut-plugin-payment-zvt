# Erster Tag mit einem neuen Kartenterminal: Einrichtung und Testblatt

Für das Geschäft, etwa 45 Minuten. Englisch: [first-day.md](first-day.md). Geschrieben für ein mobiles Android-Terminal mit ZVT über WLAN neben einer
Android-Kasse. Bei anderen ZVT-Terminals ist der Ablauf gleich, nur die Menünamen sind anders. Das Plugin wurde bisher nur mit Simulatoren getestet. Eine
Zertifizierung oder Zulassung wird nicht behauptet. **Nur der Inhaber benutzt eine echte Karte.** Jede Zahlung hier ist echtes Geld, bis sie storniert ist.
Machen Sie das, bevor das Geschäft mit dieser Kasse verkauft: Jeder Testverkauf wird wie jeder andere Verkauf aufgezeichnet.

**Bereitlegen:** das geladene und vom Anbieter freigeschaltete Terminal, die Menü-PIN, das ZVT-Passwort (falls es eines gibt), eine Papierrolle, den Zugang zum Router, eine Karte, dieses Blatt.

Für jeden Tag danach: die einseitige [Karte für das Personal](staff-card.de.md).

## 0. Vor dem Tag (Kasse, 10 Min., noch ohne Terminal)

- [ ] Kasse ab Version 0.47.0 (die Version steht in den Einstellungen).
- [ ] Plugins > Plugin-Store öffnen (englisch: Open Plugin Store) > **ZVT Card Terminal**, ab Version 0.2.3: herunterladen (Download), dann installieren (Install).
- [ ] Plan B: Einstellungen > Zahlungen > Kartenleser (Card readers) > **Eigenes Terminal hinzufügen** (Add your own terminal), Name zum Beispiel „Terminal von Hand“. Das Personal benutzt es, wenn die
      Verbindung zwischen Kasse und Terminal ausfällt. Danach gibt es beim Bezahlen diese Tasten. **Karte (ZVT-Terminal)** (Card (ZVT terminal)): das verbundene Terminal.
      **Kartenleser** (Card reader): das Terminal von Hand. **Karte von Hand** (Card by hand): nur ein Manager, mit PIN, für einen Verkauf, wenn die beiden anderen nicht gehen.
      Eine einfache Taste **Karte** (Card) gibt es nicht. Ist sie doch da, abschalten: Einstellungen > Zahlungen > „Einfache Taste „Karte“ neben einem verbundenen Kartenterminal behalten“ (Keep the plain Card button beside a connected card terminal). Etwas eingeben, auf „Bezahlen“ und **Kartenleser** tippen: Die Frage „Which reader?“ muss erscheinen.
      Dann auf „Choose another method“ (andere Zahlungsart wählen) und „Neuer Verkauf“ (New sale) tippen. Gibt es keine Taste Kartenleser: uns anrufen. Heißen die Tasten an Ihrer Kasse anders, die Karte für das Personal ändern.
- [ ] Vom Anbieter schriftlich: Terminal-ID (TID), Port für die Kassenverbindung (ZVT), ZVT-Passwort, Menü-PINs, Hotline, und ob Storno und Gutschrift erlaubt sind.
- [ ] Automatischer Kassenschnitt des Anbieters: aus, oder die Uhrzeit ist bekannt. Er darf nicht während der Öffnungszeit laufen.
- [ ] Diagnosemodus (Diagnostic mode): Wir geben Ihnen einen Code. Kurz vor den Tests in den Einstellungen unter Diagnosemodus eingeben, damit wir den technischen Teil sehen.
- [ ] Eine Liste auf Papier für Erstattungen von Hand am Terminal: Datum, Uhrzeit, Belegnummer des Verkaufs, Betrag, Belegnummer des Terminals, Name des Managers.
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
| 2 | Verkauf 1 an der Kasse erstatten. | Das Terminal verlangt die Karte, die Kasse zeigt die Erstattung. Lehnt das Terminal Gutschriften ab (mit einer girocard üblich): Text aufschreiben, am Terminal stornieren, in die Liste auf Papier eintragen und für diesen Verkauf nichts mehr zurückzahlen. Ein Manager trägt es sofort an der Kasse ein: Verkauf 1 im Kassenjournal (Journal) öffnen, **nur zum Öffnen der Anzeige** auf „Erstatten“ (Refund) tippen, dann **Am Kartenterminal schon zurückgezahlt** (Already paid back on the card terminal) und **Als zurückgezahlt erfassen** (Record as paid back). Auf dieser Anzeige nie auf die Taste „Erstatten“ tippen. Das Terminal muss dabei ruhig bleiben. Trägt die Kasse es nicht ein: uns anrufen. | |
| 3 | Für 1,00 verkaufen, am Terminal abbrechen. | Kasse: abgebrochen, nichts belastet, der Warenkorb ist noch da. | |
| 4 | Noch einmal bezahlen, an der Kasse auf „Abbrechen“ tippen. | Das Terminal hört auf, der Warenkorb ist noch da. | |
| 5 | Anzeige des Terminals 6 Minuten aus lassen, dann bezahlen. | Das Terminal wacht auf und zeigt den Betrag. Wenn nicht: von Hand wecken, noch einmal bezahlen, aufschreiben. | |
| 6 | Zwei Zahlungen über 1,00 direkt nacheinander, die zweite mit einer girocard. Die zweite weder stornieren noch erstatten: Sie wird für Nr. 12 gebraucht. | Beide bezahlt, zwei Belege. | |
| 7 | Terminal ausschalten, dann bezahlen. | Kasse: Terminal nicht verbunden, nichts belastet. | |
| 8 | **Netzwerk trennen.** 1,00 starten. Wenn das Terminal die Karte verlangt, das WLAN **der Kasse** ausschalten, dann die Karte an das Terminal halten. | Kasse: Die Karte wurde vielleicht belastet, keine weitere Zahlung annehmen. Sie darf **nicht** „abgelehnt“ oder „bezahlt“ sagen. (Sonst STOPP.) | |
| 9 | WLAN einschalten. Warten, bis das Terminal seine normale Anzeige zeigt, dann noch eine Minute. Beleg **und** Journal ansehen: Wurde die Zahlung gemacht oder vom Terminal zurückgenommen? | Beleg und Journal stimmen überein, und die Antwort ist klar. Aufschreiben, was davon und nach wie vielen Sekunden. Danach folgt ein Manager dem Abschnitt „Wenn eine Zahlung nicht klar ist“ weiter unten. | |
| 9a | **Von selbst zurückgenommen.** Für 2,00 mit geteilter Zahlung (englisch: Split) verkaufen: 1,00 mit Karte, bezahlt; dann die zweiten 1,00 mit Karte am Terminal abbrechen. | Das Terminal nimmt die ersten 1,00 von selbst zurück, einmal (Beleg: Storno). Meldet die Kasse eine nicht bestätigte Zahlung: beide Belege aufheben und ihre Beleg- und Trace-Nummern aufschreiben. (STOPP, wenn die ersten 1,00 belastet bleiben und die Kasse nichts meldet, oder wenn sie zweimal zurückkommen.) | |
| 9b | Am Terminal die erste Zahlung aus 9a mit ihrer Belegnummer noch einmal stornieren. | Das Terminal lehnt ab, weil sie schon storniert ist. Text und Code aufschreiben. (Nimmt es das Storno an: STOPP, uns anrufen.) | |
| 10 | Kassenschnitt am Terminal. Die Summe mit der Kartensumme der Kasse vergleichen. | Gleich, oder jeder Unterschied ist erklärt: ein Storno von Hand aus Nr. 2, das kein Manager an der Kasse eingetragen hat, oder die Zahlung aus Nr. 8, wenn die Kasse sie nicht gebucht hat. | |
| 11 | Am nächsten Morgen: beide einschalten, nichts verstellen, 0,01 bezahlen. | Bezahlt. Wenn nicht: Hat sich die Adresse des Terminals geändert? | |
| 12 | **Erstattung nach dem Kassenschnitt.** Am nächsten Morgen, mit einer girocard: Ein Manager erstattet die zweite Zahlung aus Nr. 6 an der Kasse, einmal. | Entweder erstattet das Terminal auf die Karte: fertig. Oder es lehnt ab: Die Kasse zeigt, dass die Erstattung abgelehnt wurde, und bucht nichts. Text und Code des Terminals aufschreiben. Belege, Journal und den Bericht vom Kassenschnitt ansehen (nach einem Kassenschnitt kann das Journal leer sein, das beweist nichts). Dort darf keine Gutschrift und kein Storno dieser Zahlung stehen. Ist das nicht klar: kein Bargeld, uns anrufen. Nur wenn klar ist, dass kein Geld zurückgegangen ist, auf derselben Anzeige bei **Erstattung auf** (Refund to) **Bar** (Cash) wählen, einmal auf „Erstatten“ (Refund) tippen und, erst wenn die Kasse die Retoure erfasst hat, 1,00 aus der Kassenlade nehmen. Den Beleg des Terminals zusammen mit dem Kassenbeleg aufbewahren. Die Kasse erfasst eine Retoure, und der Beleg ist signiert wie jeder andere. (STOPP, wenn das Terminal eine Gutschrift zeigt, obwohl die Kasse „abgelehnt“ gemeldet hat. Meldet die Kasse „nicht bestätigt“: kein Bargeld, weiter mit dem Abschnitt über nicht bestätigte Erstattungen unten.) | |

Danach jede noch offene Testzahlung stornieren oder erstatten (die zweite aus Nr. 6 erst mit Nr. 12) und im Journal des Terminals prüfen.
**Nie beides:** Eine Zahlung, die am Terminal storniert wurde, darf an der Kasse nicht noch einmal auf die Karte oder bar erstattet werden. Ihre Belegnummer für uns aufschreiben.

**Außerdem aufschreiben:** Modell und Softwarestand des Terminals, Terminal-ID (TID), IP-Adresse, Port, Anbieter, ob die Belegnummern nach dem Kassenschnitt wieder bei 1 anfangen
(das muss bekannt sein, bevor die Kasse selbst stornieren darf), Fotos von Fehlertexten. Nie eine Karte oder eine ganze Kartennummer fotografieren.

## 4. Kann das Geschäft starten?

| Ergebnis | Entscheidung |
|---|---|
| Nr. 1, 3, 4, 6, 7, 8, 9 und 10 wie erwartet | **Ja**, starten. Nr. 11 folgt am nächsten Morgen vor dem Öffnen. |
| Nr. 2: Das Terminal lehnt Gutschriften ab, aber ein Storno am Terminal geht | Ja, aber **nur ein Manager erstattet**. Vor jeder Erstattung prüft der Manager die Liste auf Papier, Belege und Journal des Terminals und diesen Verkauf an jeder Kasse: Wurde schon etwas zurückgegeben, auch bar, dann kein Storno und kein Bargeld, uns anrufen. Nach einem Storno von Hand: die Belegnummer des Terminals in die Liste eintragen, es sofort an der Kasse eintragen wie in Nr. 2 (nur an der Hauptkasse und nur für einen Verkauf von dort), auf dieser Anzeige nie auf die Taste „Erstatten“ tippen, kein Bargeld dafür geben und uns die Liste am selben Tag schicken. |
| Nr. 5: Das Terminal wacht nicht von selbst auf | Ja. Das Personal weckt es vor jeder Zahlung. |
| Nr. 9: Beleg und Journal stimmen nicht überein, oder die Antwort ist nicht klar | **Nein.** |
| Nr. 9a: Die Kasse **meldet** die Zahlung als nicht bestätigt | Ja, aber keine geteilte Zahlung mit zwei Karten, bis wir geantwortet haben, und ein Manager sieht jeden Abend unter Einstellungen > Zahlungen > **Zahlungen mit Handlungsbedarf** (Payments needing attention) nach. Die Kasse nimmt eine Zahlung auch dann von selbst zurück, wenn sie einen bezahlten Verkauf nicht abschließen kann. |
| Nr. 9a: Die ersten 1,00 bleiben belastet und die Kasse meldet nichts, oder sie kommen zweimal zurück | **Nein.** |
| Nr. 9b: Das Terminal nimmt das zweite Storno an | **Nein.** Der Kunde könnte das Geld zweimal bekommen. |
| Irgendein **STOPP**, ein abweichender Betrag, zwei Belastungen für eine Zahlung oder eine ganze Kartennummer auf einem Beleg | **Nein.** Das Terminal von Hand benutzen (Plan B auf der Karte für das Personal) und uns anrufen. |
| Nr. 11: am Morgen keine Verbindung | Mit Plan B starten. Die Adresse des Terminals prüfen, dann uns anrufen. |
| Nr. 12: Die Kasse meldet „abgelehnt“, und die Erstattung in bar klappt | Ja. Für echte Kunden wie auf der Karte für das Personal: Zuerst prüft ein Manager, dann einmal bar. |
| Nr. 12: Das Terminal lehnt ab, aber die Kasse erfasst die Erstattung in bar nicht | Ja, aber kein Bargeld geben, nicht noch einmal versuchen und uns anrufen. Nach dem Kassenschnitt keine Erstattung an der Kasse, bis wir geantwortet haben. |
| Nr. 12: Das Terminal lehnt ab, aber die Kasse meldet „nicht bestätigt“ | Ja, aber nach dem Kassenschnitt keine Erstattung an der Kasse und kein Bargeld, bis wir geantwortet haben. |

**Am selben Tag an uns schicken:** dieses Blatt ausgefüllt (ein Foto reicht); Fotos der Belege von Nr. 1, 2, 8, 9a und 9b und vom Kassenschnitt (der Beleg von Nr. 12 folgt am nächsten Tag); und im Menü der Kasse **Problem melden** (Report an issue)
mit dem Text „Kartenterminal Test“, damit wir den technischen Teil bekommen. Belege dürfen die letzten vier Ziffern einer Karte zeigen, nie mehr.

## Wenn eine Zahlung nicht klar ist

Für einen Manager. Die Kasse sagt „Die Karte wurde vielleicht belastet“ (The card may have been charged). Nach einer unterbrochenen Verbindung kann die Kasse das nicht selbst herausfinden, nur das Terminal weiß es. Bis es klar ist,
für diesen Verkauf kein Geld annehmen, weder mit Karte noch bar.

1. **Einmal** noch auf „Bezahlen“ (Pay) tippen (dieselbe Taste, **Karte (ZVT-Terminal)**), und nur, wenn das noch niemand getan hat, niemand für diesen Verkauf auf anderem Weg Geld genommen hat und niemand etwas am Terminal eingetippt hat. Verlangt das Terminal danach
   die Karte, ist es diese Zahlung: dort zu Ende führen. Meldet die Kasse jetzt „bezahlt“, sind Sie fertig. Ist es immer noch nicht klar: nicht mehr tippen.
2. Warten, bis das Terminal seine normale Anzeige zeigt, dann noch eine Minute. Beleg **und** Journal lesen. Nach einem Kassenschnitt kann das Journal leer sein, das beweist nichts.
3. Die Waren, den Betrag und die Belegnummer des Terminals aufschreiben. Die Kasse behält die Waren nicht.
4. **Sicher bezahlt und nicht zurückgenommen:** nicht noch einmal belasten. Auf „Neuer Verkauf“ (**New sale**) tippen. Die Kasse sagt dann, man solle die Zahlung beim Anbieter prüfen und dort bei Bedarf erstatten: **nicht erstatten**, der Kunde hat diese Waren bezahlt. Dieselben Waren neu eingeben. „Bezahlen“ und **Kartenleser** (Card reader) tippen und das Terminal von Hand wählen (Plan B). Die Kasse bittet, den Betrag
   am Terminal einzutippen: **dort nichts eintippen**, der Kunde hat schon bezahlt. Auf „Bezahlt“ (**Paid**) tippen. Dann Einstellungen > Zahlungen > **Zahlungen mit Handlungsbedarf** (Payments needing attention) öffnen und für die alte Zahlung
   „Als erledigt markieren“ (**Mark as handled**) wählen, mit der Belegnummer des Terminals als Notiz. Die Kasse fragt nach der Manager-PIN. **Nicht „Anbieter fragen“ (Ask the provider):** Ist die Zahlung dort bezahlt, schickt die Kasse das Geld zurück.
5. **Sicher nicht bezahlt oder vom Terminal zurückgenommen:** auf „Neuer Verkauf“ (New sale) tippen, die alte Zahlung als erledigt markieren (Mark as handled), dann die Waren neu eingeben und die Zahlung neu annehmen.
6. **Alles andere:** nichts annehmen, nichts eintragen, uns anrufen.

Dieselben Schritte gelten, wenn die Kasse während einer Zahlung neu gestartet wurde. Der Verkauf auf dem Bildschirm ist dann leer, Schritt 1 geht also nicht: mit Schritt 2 beginnen. Der Text der Kasse sagt, dass „Neuer Verkauf“ den Verkauf löscht: Das macht nur ein Manager, und nur in dieser Reihenfolge.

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
