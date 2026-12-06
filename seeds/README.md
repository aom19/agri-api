# Date de test

Doar pentru dezvoltare, pe baza locală.

| Comandă | Ce face |
|---|---|
| `make seed` | Golește și repune datele fermei (`seed.sql`), apoi creează conturile de test. |
| `make seed-accounts` | Doar conturile de test (`test_accounts.sql`). Nu golește nimic, se poate rula oricând. |
| `make seed-seasons` | Trei sezoane complete pentru rapoarte (`seasons/`). |
| `make seed-farm` | Ferma simulată (T66) într-o bază separată, `agri_farm`: o recreează, aplică migrațiile, încarcă conturile de test și `farm/ferma.sql`. Pornește API-ul pe ea cu `make run DB_NAME=agri_farm`. |

## Ferma simulată (T66)

`farm/ferma.sql` e generat de `python3 seeds/farm/generate.py` (determinist; nu edita fișierul SQL). Ferma: 36 de
parcele (~447 ha) lângă Cantemir, 5 culturi în asolament, 8 utilaje, 13 echipamente, 6 operatori (Ion, Vasile și
Elena sunt conturile de test; Gheorghe Lungu, Nicolae Cebotari și Andrei Bivol n-au cont utilizabil până când managerul le pune o parolă provizorie din Operatori, T68). Sezonul
2025/2026 e complet; sezonul 2026/2027 are lucrările de toamnă, o arătură în lucru și două planificate.
„Azi” pentru fermă e 6.12.2026 (`TODAY` în generator).

Comanda lucrează direct pe `DB_HOST:DB_PORT` din `.env` (localhost:5432), nu prin `docker exec`. Baza principală
nu e atinsă; ca s-o înlocuiești cu ferma: `make seed-farm FARM_DB=agri_db FORCE=1`. Regenerează fișierul după
fiecare migrare care schimbă tabelele fermei (testul `TestFarmSeed_FullSeasonWithPlausibleNumbers` îl încarcă).

## Conturi de test (T67)

Toate au parola **`AgriTest2026!`**, e-mailul confirmat și nu cer schimbarea parolei.

| Rol | E-mail | Nume |
|---|---|---|
| admin | `admin@agrierp.test` | Ana Admin |
| manager | `manager@agrierp.test` | Mihai Manager |
| operator | `operator1@agrierp.test` | Ion Operator |
| operator | `operator2@agrierp.test` | Vasile Operator |
| operator | `operator3@agrierp.test` | Elena Operator |
| viewer | `viewer@agrierp.test` | Victor Vizitator |
| operator | fără e-mail, telefon **`0700 000 014`** | Petru Telefon |

Petru Telefon (T68) e operatorul fără e-mail: la autentificare scrie numărul de telefon în loc de
e-mail (merge și `+40 700 000 014`). Ceilalți au și ei telefon în profil (`0700 000 001`, `011`–`013`)
și pot intra la fel.

Rularea din nou a scriptului readuce conturile la starea de mai sus (rol, parolă, cont activ).
În frontend, când rulează în modul de dezvoltare (`npm run dev`), pagina de autentificare are
butoanele „Intră ca…” pentru fiecare cont: te deconectezi și intri imediat ca alt rol. Build-ul de
producție nu le conține.

Parolele sunt publice în repository: conturile `@agrierp.test` nu trebuie create niciodată pe o
instalare reală.
