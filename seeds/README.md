# Date de test

Doar pentru dezvoltare, pe baza locală.

| Comandă | Ce face |
|---|---|
| `make seed` | Golește și repune datele fermei (`seed.sql`), apoi creează conturile de test. |
| `make seed-accounts` | Doar conturile de test (`test_accounts.sql`). Nu golește nimic, se poate rula oricând. |
| `make seed-seasons` | Ferma pe cinci sezoane (T85, T93), pe terenurile din jurul Lingurii: creează conturile de test și încarcă `seasons/sezoane.sql` în baza principală. |
| `make seed-farm` | Ferma simulată (T66) într-o bază separată, `agri_farm`: o recreează, aplică migrațiile, încarcă conturile de test și `farm/ferma.sql`. Pornește API-ul pe ea cu `make run DB_NAME=agri_farm`. |

## Ferma pe cinci sezoane (T85, T93)

`seasons/sezoane.sql` e generat de `python3 seeds/seasons/generate.py` (determinist; nu edita fișierul SQL).
Se încarcă în baza principală cu `make seed-seasons` și se poate rula de câte ori e nevoie.

- **Terenurile (T93):** cele din `seasons/terenuri.json`, 37 de terenuri (~1.980 ha) în jurul satului Lingura,
  raionul Cantemir, la cel mult ~7 km de sat: 14 la Lingura, 5 la Popovca, 5 la Crăciun, 2 spre Cîrpești și 11
  spre Tartaul. Contururile sunt trase după imaginea din satelit, pe blocurile de arabil (ocolesc pădurile,
  satele și viile). Un teren care există deja în bază (după numărul cadastral) rămâne cum e, chiar redenumit
  sau cu altă suprafață; cele care lipsesc se creează; terenurile din prima variantă a fermei, împrăștiate prin
  raion (Cahul, Plopi, Gotești, Tartaul, Cîrpești vechi), se șterg. Alte terenuri adăugate de tine rămân.
- **Ce mai rămâne:** conturile.
- **Ce se reface de la zero:** utilajele, echipamentele, resursele, template-urile, pachetele de lucrări,
  sezoanele, culturile pe terenuri, lucrările, alimentările, mișcările de stoc, notificările, analizele AI și
  istoricul meteo.
- **Ferma:** ~1.980 ha, 35 de terenuri cu culturi (cele două vii nu primesc culturi), 17 utilaje, 28 de echipamente, 14 operatori
  (Ion, Vasile, Elena și Petru Telefon sunt conturile de test; ceilalți sunt operatorii din `seed.sql`, regăsiți
  după telefon), 7 culturi în asolament, 33 de template-uri și 9 pachete de lucrări.
- **Sezoanele:** 2022/2023 – 2025/2026 sunt complete, cu anul lor: motorină și îngrășăminte scumpe în 2022,
  secetă în 2024 (un porumb compromis), îngheț târziu în 2025, grindină în mai 2026. 2026/2027 are lucrările de
  toamnă: o arătură în lucru, două planificate și una întârziată față de „azi” (7.12.2026, `TODAY` în generator).
- **Terenurile mari:** lucrarea se împarte pe două echipaje care lucrează în paralel (două lucrări, „1/2” și „2/2”).
- **Vânzările:** în tranșe, aproape de prețul pieței din tabul „Prețuri de piață”; o parte din recolta lui 2026
  e încă în stoc.

Regenerează fișierul după fiecare migrare care schimbă tabelele fermei (testul
`TestSeasonsSeed_FiveSeasonsOnExistingFields` îl încarcă de două ori, peste terenurile din `seed.sql`).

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
