# Security and LAN exposure

What this plugin exposes, plainly:

- **Plain TCP, no peer authentication.** ZVT over TCP (PA00P016 rev 04) has no TLS. Anyone on the same network can connect to the
  terminal's ECR port and talk to it, and can read the traffic. PA00P015 13.14 mentions TLS for later transport revisions; the host's `tcp_*` has none.
- **The password is sent in clear** in registration, reversal, refund and end-of-day. It is a secret setting here (sealed at rest by the till,
  never logged, never in plugin storage) but a network sniffer sees it. Keep the terminals on a separate network (VLAN or a dedicated
  router) and do not share it with guest Wi-Fi.
- **Reach.** The plugin can connect to the two saved addresses only (`tcp:@setting` grants, checked by the host on open, write and read),
  never to the internet. It opens no listener and no inbound port. It accepts only private and loopback IP addresses.
  Whoever may edit the address settings (managers) moves the grant.
- **Card data.** The decoder keeps the card brand and the last four digits and drops everything else at once. No card number, name, track
  or EMV data reaches an answer, a log, storage or a result. With "print card slips on the till" the slip text does; card
  numbers in it are masked before anything else sees them (a digit run of 13 to 19 that passes the Luhn check). Tests grep answers, logs and storage for the simulator's full test number.
- **One session.** Whether a terminal serves only one ECR session at a time is UNVERIFIED. The plugin keeps one live payment connection per terminal, and one event at a time uses a terminal.
- **Public repo.** No pilot addresses, business names, passwords or real card numbers (RFC 5737 / test numbers only).

No certification, approval or compliance statement is made or implied by this plugin or its documents. Germany is not live; any German
pilot is a shadow pilot. Wording for the install prompt and listing awaits the legal review (ADR-0233 Q9).
