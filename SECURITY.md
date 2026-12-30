# Sicherheitsrichtlinie

## Unterstützte Versionen

Sicherheitsfixes gibt es nur für das jeweils neueste
[Release](https://github.com/rleusmann/bwenv/releases/latest).

## Schwachstelle melden

Bitte **kein öffentliches Issue** anlegen, sondern vertraulich über GitHub melden:
[Schwachstelle melden](https://github.com/rleusmann/bwenv/security/advisories/new)
(*Security → Report a vulnerability*). Meldungen auf Deutsch oder Englisch sind willkommen.

Hilfreich sind:

- bwenv-Version (`bwenv --version`), Betriebssystem und Version der `bw`-CLI
- Schritte zum Nachstellen und mögliche Auswirkungen

Bitte **keine echten Secrets**, Master-Passwörter oder Session-Keys mitschicken.

## Umfang

Besonders relevant sind Wege, auf denen

- Secrets oder das Master-Passwort in Logs, Fehlermeldungen oder auf der Platte landen,
- andere Benutzer auf den Agent-Socket zugreifen können,
- eine nicht per `bwenv allow` freigegebene `bwenv.yaml` automatisch geladen wird,
- bwenv das Touch-ID-Credential ohne biometrische Prüfung verwendet.

Bekannte Grenzen des Designs, etwa dass Env-Vars für den Owner und root lesbar sind oder dass
unsignierte Builds das Touch-ID-Gate nur im Prozess prüfen, stehen in der
[README](README.md#architektur-kurzfassung).

Schwachstellen in Bitwarden, der `bw`-CLI oder Vaultwarden bitte direkt beim jeweiligen Projekt melden.
