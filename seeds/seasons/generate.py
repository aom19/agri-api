#!/usr/bin/env python3
"""
Ferma pe cinci sezoane (T85, T93): generează seeds/seasons/sezoane.sql.

Terenurile fermei sunt cele din seeds/seasons/terenuri.json: 37 de terenuri, ~1.980 ha, în jurul satului
Lingura din raionul Cantemir (T93). Cele care există deja în bază (după numărul cadastral) rămân cum
sunt, cele care lipsesc se creează, iar terenurile din prima variantă a fermei, împrăștiate prin raion,
se scot. Peste ele se pune, de la zero, o fermă din sudul Moldovei: 17 utilaje, 28 de
echipamente, 14 operatori, 7 culturi în asolament, template-uri și pachete de lucrări. Sezoanele
2022/2023 – 2025/2026 sunt complete (de la discuitul miriștii la vânzarea recoltei), iar 2026/2027
are lucrările de toamnă, cu o arătură în lucru, câteva planificate și una întârziată față de „azi”.

Motorul e cel al fermei simulate (seeds/farm/generate.py, T66), dus pe mai mulți ani:
  - lucrările sunt programate pe utilaje, echipamente și operatori, pe zile de lucru (T60), o dată
    planificat și o dată „real”, cu ploile din istoricul meteo simulat și cu defecțiuni;
  - pe terenurile mari lucrarea se împarte pe două echipaje care lucrează în paralel;
  - alimentări zilnice (T59/T62), consum la finalizare după normă (T63), tarife pe oră (T77);
  - achiziții la prețuri care se schimbă în timp (motorina și îngrășămintele scumpe în 2022),
    recolte după cum a fost anul (seceta din 2024), vânzări în tranșe, aproape de prețul pieței;
  - o cultură compromisă, o lucrare abandonată, lucrări peste normă, istoric meteo la 6 ore.

Stocul, costul și prețul mediu ponderat sunt calculate aici, în ordine cronologică, la fel ca în
aplicație (T50).

Determinist: același fișier la fiecare rulare. Rulează: python3 seeds/seasons/generate.py
Se încarcă cu `make seed-seasons` (vezi seeds/README.md), după seeds/test_accounts.sql.
"""
import json
import math
import random
from dataclasses import dataclass, field as dc_field
from datetime import date, datetime, time, timedelta
from pathlib import Path
from zoneinfo import ZoneInfo

HERE = Path(__file__).resolve().parent
OUT = HERE / "sezoane.sql"
TZ = ZoneInfo("Europe/Chisinau")
TODAY = date(2026, 12, 7)  # „azi” pentru fermă; fix, ca fișierul să fie determinist
CUTOFF = datetime.combine(TODAY, time(0, 0))  # nimic nu s-a lucrat azi
HORIZON = TODAY + timedelta(days=6)  # lucrările de după nu sunt încă planificate
START = date(2022, 8, 1)
YEARS = [2023, 2024, 2025, 2026, 2027]  # anul de recoltă al fiecărui sezon


def q(s):
    return "NULL" if s is None else "'" + str(s).replace("'", "''") + "'"


def num(x, digits=4):
    return "NULL" if x is None else f"{round(x + 0.0, digits):.{digits}f}".rstrip("0").rstrip(".") if digits else str(int(x))


def ts(dt):
    return "NULL" if dt is None else q(dt.replace(tzinfo=TZ).isoformat())


def r2(x):
    return round(x + 1e-9, 2)


def at(d, h, m=0):
    return datetime.combine(d, time(h, m))


def season_name(year):
    return f"Sezon {year - 1}/{year}"


# ─── Oameni ──────────────────────────────────────────────────────────────────
# Operatorii 1–3, Petru Telefon și managerul sunt conturile de test (seeds/test_accounts.sql); ceilalți
# sunt operatorii fermei, aceiași ca în seeds/seed.sql: regăsiți după telefon, creați dacă lipsesc, fără
# parolă utilizabilă până le pune managerul una (T68). Cei fără e-mail primesc o adresă tehnică.
# (cheie, e-mail, prenume, nume, telefon, lei/oră, ore/zi)
PEOPLE = [
    ("op1", "operator1@agrierp.test", None, None, None, 115, 9),
    ("op2", "operator2@agrierp.test", None, None, None, 125, 10),
    ("op3", "operator3@agrierp.test", None, None, None, 105, 9),
    ("petru", "operator-telefon@fara-email.local", None, None, None, 95, 9),
    ("mihai", "mihai.popescu@agri.ro", "Mihai", "Popescu", "+37369100002", 115, 9),
    ("gheorghe", None, "Gheorghe", "Dănilă", "+37369100003", 105, 9),
    ("ionc", None, "Ion", "Constantin", "+37369100004", 105, 9),
    ("vasilem", "vasile.marin@agri.ro", "Vasile", "Marin", "+37369100005", 120, 10),
    ("dumitru", None, "Dumitru", "Florescu", "+37369100006", 100, 9),
    ("nicolae", "nicolae.stancu@agri.ro", "Nicolae", "Stancu", "+37369100007", 95, 9),
    ("florin", None, "Florin", "Gheorghiu", "+37369100008", 90, 9),
    ("octavian", "octavian.rus@agri.ro", "Octavian", "Rus", "+37369100009", 95, 9),
    ("petrum", None, "Petru", "Moldovan", "+37369100010", 85, 8),
    ("radu", None, "Radu", "Nistor", "+37369100014", 90, 9),
]
MANAGER = "manager"

# ─── Utilaje: cheie, nume, cod, tip, marcă, model, an, nr., contor în august 2022, lei/oră (fără motorină), note
MACHINES = [
    ("jd8", "TR-JOHNDEERE-8R370-01", "MCH-0001", "tractor", "John Deere", "8R 370", 2021, "AGR 101", 1250.0, 480, "Tractor greu: arat, scarificat, discuit"),
    ("mag", "TR-CASEIH-MAGNUM340-02", "MCH-0002", "tractor", "Case IH", "Magnum 340", 2019, "AGR 102", 3480.0, 450, "Tractor greu: arat și discuit"),
    ("fendt", "TR-FENDT-724VARIO-03", "MCH-0003", "tractor", "Fendt", "724 Vario", 2019, "AGR 103", 2990.0, 330, "Semănat păioase, pregătirea patului germinativ"),
    ("jd6", "TR-JOHNDEERE-6R185-04", "MCH-0004", "tractor", "John Deere", "6R 185", 2018, "AGR 104", 4380.0, 300, "Semănat prășitoare, fertilizat, prășit"),
    ("puma", "TR-CASEIH-PUMA240-05", "MCH-0005", "tractor", "Case IH", "Puma 240", 2020, "AGR 105", 1870.0, 320, "Pregătirea patului germinativ și semănat"),
    ("valtra", "TR-VALTRA-T254-06", "MCH-0006", "tractor", "Valtra", "T254", 2022, "AGR 106", 140.0, 310, "Fertilizat, remorcă la recoltat"),
    ("nh", "TR-NEWHOLLAND-T7270-07", "MCH-0007", "tractor", "New Holland", "T7.270", 2017, "AGR 107", 5560.0, 280, "Remorcă la recoltat, balotat paie"),
    ("zetor", "TR-ZETOR-FORTERRA140-08", "MCH-0008", "tractor", "Zetor", "Forterra 140", 2016, "AGR 108", 5210.0, 190, "Cosit, balotat, erbicidat cu mașina tractată"),
    ("mtz", "TR-BELARUS-MTZ1221-09", "MCH-0009", "tractor", "Belarus", "MTZ 1221.2", 2012, "AGR 109", 9640.0, 150, "Greblat și transport de baloți"),
    ("claas", "CB-CLAAS-LEXION780-01", "MCH-0010", "combine", "Claas", "Lexion 780", 2019, "AGR 110", 1630.0, 1050, "Combina principală"),
    ("s780", "CB-JOHNDEERE-S780-02", "MCH-0011", "combine", "John Deere", "S780", 2021, "AGR 111", 520.0, 1100, "A doua combină"),
    ("hardi", "SP-HARDI-ALPHAEVO-01", "MCH-0012", "sprayer", "Hardi", "Alpha Evo 5100", 2020, "AGR 112", 1180.0, 340, "Erbicidat și tratamente, rampă de 36 m"),
    ("kamaz", "ST-KAMAZ-65115-01", "MCH-0013", "small_truck", "KAMAZ", "65115", 2014, "AGR 113", 11200.0, 190, "Transport recoltă"),
    ("man", "ST-MAN-TGS-02", "MCH-0014", "small_truck", "MAN", "TGS 26.400", 2017, "AGR 114", 7350.0, 200, "Transport recoltă"),
    ("sprinter", "ST-MERCEDES-SPRINTER-03", "MCH-0015", "small_truck", "Mercedes", "Sprinter 519", 2019, "AGR 115", 3100.0, 110, "Aprovizionare la semănat: sămânță și îngrășăminte"),
    ("duster", "CAR-DACIA-DUSTER-01", "MCH-0016", "car", "Dacia", "Duster", 2020, "AGR 116", 2260.0, 60, "Mașina agronomului"),
    ("mf", "TR-MASSEY-7720-10", "MCH-0017", "tractor", "Massey Ferguson", "7720", 2014, "AGR 117", 8125.0, 250, "Scos din exploatare în 2022, de vânzare"),
]
MACHINE_STATUS = {"s780": ("maintenance", "Revizie după campania de porumb"), "mf": ("inactive", None)}
MACHINE_FUEL = {"duster": "gasoline"}
# operatorii obișnuiți ai fiecărui utilaj, în ordinea preferinței
DRIVERS = {"jd8": ["op1", "dumitru"], "mag": ["mihai", "nicolae"], "fendt": ["gheorghe", "ionc"], "jd6": ["ionc", "gheorghe"],
           "puma": ["dumitru", "nicolae"], "valtra": ["nicolae", "florin"], "nh": ["florin", "radu"], "zetor": ["radu", "florin"],
           "mtz": ["petrum", "radu"], "claas": ["op2"], "s780": ["vasilem"], "hardi": ["op3"],
           "kamaz": ["octavian", "petrum"], "man": ["petru", "octavian"], "sprinter": ["petrum", "petru", "octavian"]}
# litri pe oră când utilajul e în echipajul de sprijin
SUPPORT_LPH = {"kamaz": 11.0, "man": 10.0, "nh": 8.5, "valtra": 8.5, "sprinter": 4.5}
# defecțiuni: utilajul nu lucrează în zilele astea (doar în programarea „reală”)
BREAKDOWNS = {
    "mag": [(date(2023, 4, 11), date(2023, 4, 18)), (date(2025, 10, 20), date(2025, 10, 24))],
    "claas": [(date(2024, 7, 4), date(2024, 7, 7))],
    "s780": [(date(2025, 9, 9), date(2025, 9, 13))],
    "puma": [(date(2026, 4, 8), date(2026, 4, 15))],
    "hardi": [(date(2023, 5, 8), date(2023, 5, 10)), (date(2026, 5, 20), date(2026, 5, 22))],
}

# ─── Echipamente: cheie, nume, cod, tip, marcă, model, an, lățime, capacitate
IMPLEMENTS = [
    ("plug1", "PL-LEMKEN-DIAMANT16-01", "IMP-0001", "plow", "Lemken", "Diamant 16 (8 brazde)", 2020, 4.0, None),
    ("plug2", "PL-KVERNELAND-PG100-02", "IMP-0002", "plow", "Kverneland", "PG 100 (7 brazde)", 2018, 3.2, None),
    ("disc1", "DH-VADERSTAD-CARRIERXL-01", "IMP-0003", "disc_harrow", "Väderstad", "Carrier XL 825", 2021, 8.25, None),
    ("disc2", "DH-KVERNELAND-QUALIDISC-02", "IMP-0004", "disc_harrow", "Kverneland", "Qualidisc Pro 6001", 2019, 6.0, None),
    ("scar", "CV-GASPARDO-ARTIGLIO-01", "IMP-0005", "cultivator", "Maschio Gaspardo", "Artiglio 500 (scarificator)", 2019, 5.0, None),
    ("comb1", "CV-LEMKEN-KOMPAKTOR-02", "IMP-0006", "cultivator", "Lemken", "System-Kompaktor K 600", 2018, 6.0, None),
    ("comb2", "CV-KONGSKILDE-VIBROFLEX-03", "IMP-0007", "cultivator", "Kongskilde", "Vibro Flex 7400", 2017, 7.4, None),
    ("pras", "CV-GASPARDO-HL8-04", "IMP-0008", "cultivator", "Maschio Gaspardo", "HL 8 rânduri (prășitoare)", 2016, 5.6, None),
    ("sem_c1", "SE-HORSCH-PRONTO6DC-01", "IMP-0009", "seeder", "Horsch", "Pronto 6 DC", 2021, 6.0, None),
    ("sem_c2", "SE-VADERSTAD-RAPID800-02", "IMP-0010", "seeder", "Väderstad", "Rapid A 800S", 2019, 8.0, None),
    ("sem_p1", "SE-KINZE-3600-03", "IMP-0011", "seeder", "Kinze", "3600 (16 rânduri)", 2020, 11.2, None),
    ("sem_p2", "SE-GASPARDO-MTR8-04", "IMP-0012", "seeder", "Maschio Gaspardo", "MTR (8 rânduri)", 2016, 5.6, None),
    ("spread1", "FS-AMAZONE-ZATS4200-01", "IMP-0013", "fertilizer_spreader", "Amazone", "ZA-TS 4200", 2020, 36.0, 4200),
    ("spread2", "FS-RAUCH-AXIS-02", "IMP-0014", "fertilizer_spreader", "Rauch", "Axis H 30.2", 2018, 30.0, 3000),
    ("spray_t", "SP-HARDI-COMMANDER-01", "IMP-0015", "sprayer", "Hardi", "Commander 4400 (tractată, 28 m)", 2017, 28.0, 4400),
    ("rem1", "TR-KRAMPE-HALFPIPE-01", "IMP-0016", "trailer", "Krampe", "Halfpipe HP 20", 2018, None, 18000),
    ("rem2", "TR-FLIEGL-GIGANT-02", "IMP-0017", "trailer", "Fliegl", "Gigant ASW 271", 2019, None, 20000),
    ("plat", "TR-JOSKIN-WAGO-03", "IMP-0018", "trailer", "Joskin", "Wago TR 10000 (platformă de baloți)", 2015, None, 12000),
    ("hdr_c1", "HD-CLAAS-VARIO1080-01", "IMP-0019", "header", "Claas", "Vario 1080", 2019, 10.8, None),
    ("hdr_c2", "HD-JOHNDEERE-HD35F-02", "IMP-0020", "header", "John Deere", "HD35F", 2021, 10.7, None),
    ("hdr_p1", "HD-GERINGHOFF-ROTADISC-03", "IMP-0021", "header", "Geringhoff", "Rota Disc 8 (porumb)", 2019, 5.6, None),
    ("hdr_p2", "HD-JOHNDEERE-608C-04", "IMP-0022", "header", "John Deere", "608C (porumb)", 2021, 5.6, None),
    ("hdr_f1", "HD-ZURN-SUNFLOWER-05", "IMP-0023", "header", "Zürn", "Sunflower 9.0", 2019, 9.0, None),
    ("hdr_f2", "HD-NAS-876-06", "IMP-0024", "header", "NAS", "876 (floarea-soarelui)", 2021, 8.7, None),
    ("cosit", "OT-KRONE-EASYCUT-01", "IMP-0025", "other", "Krone", "EasyCut B 870 (cositoare)", 2019, 8.7, None),
    ("grebla", "OT-KUHN-GA8731-02", "IMP-0026", "other", "Kuhn", "GA 8731 (greblă)", 2018, 8.7, None),
    ("presa1", "OT-KRONE-COMPRIMA-03", "IMP-0027", "other", "Krone", "Comprima V 180 (presă de baloți)", 2017, None, None),
    ("presa2", "OT-CLAAS-ROLLANT-04", "IMP-0028", "other", "Claas", "Rollant 540 RC (presă de baloți)", 2020, None, None),
]

# ─── Resurse: cheie, nume, categorie, unitate, minim, stoc inițial, preț în august 2022, cât se cumpără o dată
RESOURCES = [
    ("motorina", "Motorină", "fuel", "L", 5000, 9000, 26.50, 0),
    ("npk", "NPK 16:16:16", "fertilizer", "kg", 1000, 4000, 17.50, 1000),
    ("azotat", "Azotat de amoniu 34,4%", "fertilizer", "kg", 1000, 0, 14.80, 1000),
    ("sem_grau", "Sămânță grâu de toamnă (C1)", "seed", "kg", 0, 0, 7.60, 1000),
    ("sem_orz", "Sămânță orz de toamnă (C1)", "seed", "kg", 0, 0, 7.20, 500),
    ("sem_rapita", "Sămânță rapiță hibrid", "seed", "kg", 0, 0, 380.0, 10),
    ("sem_porumb", "Sămânță porumb hibrid (sac 80.000 boabe)", "seed", "sac", 0, 0, 2100.0, 1),
    ("sem_floarea", "Sămânță floarea-soarelui hibrid (sac 150.000 boabe)", "seed", "sac", 0, 0, 3200.0, 1),
    ("sem_soia", "Sămânță soia (C1)", "seed", "kg", 0, 0, 14.50, 100),
    ("sem_lucerna", "Sămânță lucernă", "seed", "kg", 0, 0, 95.0, 25),
    ("erb_cereale", "Erbicid cereale păioase", "pesticide", "L", 20, 0, 410.0, 20),
    ("erb_rapita", "Erbicid rapiță (preemergent)", "pesticide", "L", 20, 0, 290.0, 20),
    ("erb_prasitoare", "Erbicid prășitoare (preemergent)", "pesticide", "L", 20, 0, 420.0, 20),
    ("fungicid", "Fungicid sistemic", "pesticide", "L", 20, 20, 640.0, 20),
    ("insecticid", "Insecticid", "pesticide", "L", 5, 6, 890.0, 5),
    ("desicant", "Desicant (diquat)", "pesticide", "L", 0, 0, 185.0, 20),
    ("plasa", "Plasă pentru baloți (rolă 3.000 m)", "other", "rolă", 2, 3, 3600.0, 2),
    ("r_grau", "Recoltă Grâu", "harvest", "t", 0, 0, 3250.0, 0),
    ("r_orz", "Recoltă Orz", "harvest", "t", 0, 0, 2850.0, 0),
    ("r_rapita", "Recoltă Rapiță", "harvest", "t", 0, 0, 7400.0, 0),
    ("r_floarea", "Recoltă Floarea-soarelui", "harvest", "t", 0, 0, 6600.0, 0),
    ("r_porumb", "Recoltă Porumb", "harvest", "t", 0, 0, 3000.0, 0),
    ("r_soia", "Recoltă Soia", "harvest", "t", 0, 0, 7700.0, 0),
    ("r_lucerna", "Recoltă Lucernă (fân, baloți)", "harvest", "t", 0, 0, 2300.0, 0),
    ("paie", "Paie baloți", "harvest", "t", 0, 0, 550.0, 0),
]
RES = {r[0]: i + 1 for i, r in enumerate(RESOURCES)}
RES_ROW = {r[0]: r for r in RESOURCES}
CROPS = [  # nume, cod, categorie, culoare, resursa de recoltă
    ("Grâu", "wheat", "cereale", "#E3B505", "r_grau"), ("Porumb", "corn", "cereale", "#F28C28", "r_porumb"),
    ("Orz", "barley", "cereale", "#D8C17A", "r_orz"), ("Floarea-soarelui", "sunflower", "oleaginoase", "#B8860B", "r_floarea"),
    ("Rapiță", "rapeseed", "oleaginoase", "#B5C934", "r_rapita"), ("Soia", "soy", "leguminoase", "#6FA35A", "r_soia"),
    ("Sfeclă de zahăr", "sugar_beet", "rădăcinoase", "#A05C7B", None), ("Lucernă", "alfalfa", "furaje", "#3E8E7E", "r_lucerna"),
]
HARVEST_RES = {c[0]: c[4] for c in CROPS if c[4]}
SUPPLIERS = {"fuel": "Petrom Moldova SRL", "fertilizer": "Agrochim Sud SRL", "seed": "Semințe Elite SRL",
             "pesticide": "Syngenta Agro Moldova", "other": "Agro Piese Cahul SRL"}
BUYERS = {"r_grau": "Trans-Oil Cereale SA", "r_orz": "Trans-Oil Cereale SA", "r_rapita": "Agro-Export Sud SRL",
          "r_floarea": "Floarea Soarelui SA", "r_porumb": "Cereale Prut SA", "r_soia": "Agro-Export Sud SRL",
          "r_lucerna": "Ferma Zootehnică Cantemir", "paie": "Ferma Zootehnică Cantemir"}

# Prețul de achiziție în timp: factor față de prețul din august 2022, pe noduri (interpolat).
# Motorina și îngrășămintele pornesc din vârful lui 2022 și se așază în 2023–2024.
PRICE_CURVES = {
    "fuel": [(date(2022, 8, 1), 1.00), (date(2022, 11, 1), 0.98), (date(2023, 3, 1), 0.86), (date(2023, 7, 1), 0.78),
             (date(2023, 10, 1), 0.86), (date(2024, 3, 1), 0.80), (date(2024, 8, 1), 0.76), (date(2025, 1, 1), 0.77),
             (date(2025, 6, 1), 0.72), (date(2025, 10, 1), 0.74), (date(2026, 4, 1), 0.79), (date(2026, 8, 1), 0.77),
             (date(2026, 12, 31), 0.76)],
    "fertilizer": [(date(2022, 8, 1), 1.00), (date(2022, 11, 1), 1.05), (date(2023, 3, 1), 0.82), (date(2023, 8, 1), 0.62),
                   (date(2024, 3, 1), 0.60), (date(2024, 8, 1), 0.58), (date(2025, 3, 1), 0.66), (date(2025, 9, 1), 0.64),
                   (date(2026, 3, 1), 0.68), (date(2026, 12, 31), 0.66)],
    "seed": [(date(2022, 8, 1), 1.00), (date(2023, 8, 1), 1.05), (date(2024, 8, 1), 1.09), (date(2025, 8, 1), 1.13),
             (date(2026, 8, 1), 1.17), (date(2026, 12, 31), 1.18)],
    "pesticide": [(date(2022, 8, 1), 1.00), (date(2023, 6, 1), 1.08), (date(2024, 6, 1), 1.02), (date(2025, 6, 1), 1.04),
                  (date(2026, 12, 31), 1.07)],
    "other": [(date(2022, 8, 1), 1.00), (date(2026, 12, 31), 1.15)],
}


# ─── Template-uri ────────────────────────────────────────────────────────────
@dataclass
class Tpl:
    name: str
    type: str
    crop: str | None
    norms: dict  # resursă → cantitate pe hectar
    kind: str  # grupa de lucru: soil, fert, seed, spray, harvest, hay
    options: list  # (utilaj, echipament, ha/oră), în ordinea preferinței
    fuel: float  # normă de motorină, L/ha
    support: tuple | None = None  # (rol, [(utilaj, echipament)])
    desc: str = ""


SUPPLY = ("supply", [("sprinter", None), ("nh", "rem1")])
TRANSPORT = ("transport", [("kamaz", None), ("man", None), ("nh", "rem1"), ("valtra", "rem2")])
SPRAYERS = [("hardi", None, 28), ("zetor", "spray_t", 17)]
TEMPLATES = {
    "discuit": Tpl("Discuit miriște", "disking", None, {}, "soil", [("jd8", "disc1", 6.5), ("mag", "disc2", 4.6)], 8.5,
                   desc="Dezmiriștit imediat după recoltare, la 10–12 cm, ca să se păstreze apa în sol."),
    "scarificat": Tpl("Scarificat", "subsoiling", None, {}, "soil", [("jd8", "scar", 2.8), ("mag", "scar", 2.5)], 21,
                      desc="Afânare adâncă (35–40 cm) fără întoarcerea brazdei, înaintea rapiței."),
    "arat": Tpl("Arat de toamnă", "plowing", None, {}, "soil", [("jd8", "plug1", 2.1), ("mag", "plug2", 1.8)], 24,
                desc="Arătură la 28–30 cm pentru culturile de primăvară."),
    "pat": Tpl("Pregătire pat germinativ", "seedbed_preparation", None, {}, "soil",
               [("puma", "comb2", 5.5), ("fendt", "comb1", 4.6), ("jd6", "comb1", 4.2)], 7.5,
               desc="O trecere cu combinatorul în ziua sau în preziua semănatului."),
    "npk": Tpl("Fertilizare de bază NPK", "fertilization", None, {"npk": 180}, "fert", [("valtra", "spread1", 16), ("jd6", "spread2", 13)], 2.2,
               desc="NPK 16:16:16 înainte de pregătirea patului germinativ."),
    "azot1": Tpl("Fertilizare cu azot, tranșa I", "fertilization", None, {"azotat": 150}, "fert", [("valtra", "spread1", 16), ("jd6", "spread2", 13)], 2.2,
                 desc="Azotat de amoniu la pornirea în vegetație (sfârșit de februarie – martie)."),
    "azot2": Tpl("Fertilizare cu azot, tranșa a II-a", "fertilization", None, {"azotat": 100}, "fert", [("valtra", "spread1", 16), ("jd6", "spread2", 13)], 2.2,
                 desc="A doua tranșă de azot: la împăiere la păioase, la 6–8 frunze la porumb."),
    "sem_grau": Tpl("Semănat grâu", "seeding", "Grâu", {"sem_grau": 220}, "seed", [("fendt", "sem_c1", 5.0), ("puma", "sem_c2", 6.2)], 6.5, SUPPLY,
                    "Epoca optimă: 25 septembrie – 15 octombrie; 220 kg/ha, la 4–5 cm."),
    "sem_orz": Tpl("Semănat orz", "seeding", "Orz", {"sem_orz": 190}, "seed", [("fendt", "sem_c1", 5.0), ("puma", "sem_c2", 6.2)], 6.5, SUPPLY,
                   "Orz de toamnă, cu câteva zile înaintea grâului; 190 kg/ha."),
    "sem_rapita": Tpl("Semănat rapiță", "seeding", "Rapiță", {"sem_rapita": 3.2}, "seed", [("fendt", "sem_c1", 5.2), ("puma", "sem_c2", 6.4)], 6.0, SUPPLY,
                      "20–31 august, 3,2 kg/ha, la 2–3 cm."),
    "sem_soia": Tpl("Semănat soia", "seeding", "Soia", {"sem_soia": 115}, "seed", [("fendt", "sem_c1", 4.8), ("puma", "sem_c2", 6.0)], 6.5, SUPPLY,
                    "Când solul are 10–12 °C la adâncimea de semănat; 115 kg/ha."),
    "sem_lucerna": Tpl("Semănat lucernă", "seeding", "Lucernă", {"sem_lucerna": 22}, "seed", [("fendt", "sem_c1", 4.8), ("puma", "sem_c2", 6.0)], 6.0, SUPPLY,
                       "Sfârșit de august, 22 kg/ha, la 1–2 cm; cultura rămâne 4–5 ani."),
    "sem_porumb": Tpl("Semănat porumb", "seeding", "Porumb", {"sem_porumb": 0.85}, "seed", [("jd6", "sem_p1", 7.0), ("fendt", "sem_p2", 3.6)], 5.5, SUPPLY,
                      "Când solul are 8–10 °C; 68.000 boabe/ha (0,85 saci)."),
    "sem_floarea": Tpl("Semănat floarea-soarelui", "seeding", "Floarea-soarelui", {"sem_floarea": 0.42}, "seed", [("jd6", "sem_p1", 7.2), ("fendt", "sem_p2", 3.7)], 5.5, SUPPLY,
                       "Când solul are 7–8 °C; 63.000 boabe/ha (0,42 saci)."),
    "erb_cereale": Tpl("Erbicidat cereale păioase", "herbicide_application", None, {"erb_cereale": 0.8}, "spray", SPRAYERS, 1.4,
                       desc="Primăvara, la înfrățire; fără vânt peste 15 km/h."),
    "erb_rapita": Tpl("Erbicidat rapiță", "herbicide_application", "Rapiță", {"erb_rapita": 2.0}, "spray", SPRAYERS, 1.4,
                      desc="Preemergent, în primele 3 zile după semănat."),
    "erb_prasitoare": Tpl("Erbicidat preemergent prășitoare", "herbicide_application", None, {"erb_prasitoare": 1.4}, "spray", SPRAYERS, 1.4,
                          desc="Porumb, floarea-soarelui și soia: imediat după semănat, pe sol reavăn."),
    "fungicid": Tpl("Tratament fungicid", "crop_treatment", None, {"fungicid": 0.8}, "spray", SPRAYERS, 1.4,
                    desc="La apariția frunzei stindard la păioase; la floarea-soarelui, la buton floral."),
    "fung_insect": Tpl("Tratament fungicid și insecticid", "crop_treatment", None, {"fungicid": 0.8, "insecticid": 0.15}, "spray", SPRAYERS, 1.4,
                       desc="La înspicare: boli ale spicului și ploșnița cerealelor."),
    "insecticid": Tpl("Tratament insecticid rapiță", "crop_treatment", "Rapiță", {"insecticid": 0.2}, "spray", SPRAYERS, 1.4,
                      desc="Toamna pentru purici și viespe, primăvara pentru gândacul lucios."),
    "desicare": Tpl("Desicare floarea-soarelui", "spraying", "Floarea-soarelui", {"desicant": 2.0}, "spray", SPRAYERS, 1.4,
                    desc="La 30–35% umiditate a semințelor, cu 10 zile înaintea recoltatului."),
    "prasit": Tpl("Prășit mecanic", "hoeing", None, {}, "soil", [("jd6", "pras", 4.0), ("zetor", "pras", 3.5)], 6.0,
                  desc="O prașilă între rânduri la porumb și floarea-soarelui, la 4–6 frunze."),
    "rec_grau": Tpl("Recoltat grâu", "harvesting", "Grâu", {}, "harvest", [("claas", "hdr_c1", 4.6), ("s780", "hdr_c2", 4.8)], 13, TRANSPORT,
                    "La 14% umiditate; unul sau două transporturi, după distanță."),
    "rec_orz": Tpl("Recoltat orz", "harvesting", "Orz", {}, "harvest", [("claas", "hdr_c1", 4.8), ("s780", "hdr_c2", 5.0)], 13, TRANSPORT,
                   "Cu 7–10 zile înaintea grâului."),
    "rec_rapita": Tpl("Recoltat rapiță", "harvesting", "Rapiță", {}, "harvest", [("claas", "hdr_c1", 4.2), ("s780", "hdr_c2", 4.4)], 12, TRANSPORT,
                      "Dimineața și seara, ca să nu se scuture silicvele."),
    "rec_soia": Tpl("Recoltat soia", "harvesting", "Soia", {}, "harvest", [("claas", "hdr_c1", 3.8), ("s780", "hdr_c2", 4.0)], 12, TRANSPORT,
                    "La 13–14% umiditate, cu aparatul de tăiere cât mai jos."),
    "rec_floarea": Tpl("Recoltat floarea-soarelui", "harvesting", "Floarea-soarelui", {}, "harvest", [("claas", "hdr_f1", 4.4), ("s780", "hdr_f2", 4.6)], 11, TRANSPORT,
                       "La 9–10% umiditate, la 10 zile după desicare."),
    "rec_porumb": Tpl("Recoltat porumb", "harvesting", "Porumb", {}, "harvest", [("s780", "hdr_p2", 3.0), ("claas", "hdr_p1", 2.9)], 17, TRANSPORT,
                      "Boabe, sub 20% umiditate; două transporturi pe terenurile mari."),
    "cosit": Tpl("Cosit lucernă", "mowing", "Lucernă", {}, "hay", [("zetor", "cosit", 5.5)], 5.0, desc="La îmbobocire – început de înflorire."),
    "greblat": Tpl("Greblat lucernă", "raking", "Lucernă", {}, "hay", [("mtz", "grebla", 7.0)], 2.5, desc="La o zi-două după cosit, dimineața, pe rouă."),
    "balotat": Tpl("Balotat lucernă", "baling", "Lucernă", {"plasa": 0.06}, "hay", [("zetor", "presa1", 4.2), ("nh", "presa2", 4.5)], 4.5,
                   desc="Baloți rotunzi, la 16–18% umiditate."),
    "paie": Tpl("Balotat paie", "baling", None, {"plasa": 0.04}, "hay", [("nh", "presa2", 5.0), ("zetor", "presa1", 4.4)], 3.8,
                desc="După recoltatul păioaselor, pe terenurile de pe care se vând paiele."),
    "transport_baloti": Tpl("Transport baloți", "bale_transport", None, {}, "hay", [("mtz", "plat", 6.0), ("valtra", "plat", 6.5)], 2.2,
                            desc="Strânsul baloților de pe teren și dusul la depozit."),
}
TPL_ID = {k: i + 1 for i, k in enumerate(TEMPLATES)}

# ─── Pachete de lucrări (T58): nume, descriere, pași (template, ziua de început față de prima lucrare)
PACKAGES = [
    ("Grâu: înființare după păioase sau rapiță", "De la dezmiriștit la semănat, când premergătoarea eliberează terenul în iunie–iulie.",
     [("discuit", 0), ("npk", 48), ("pat", 53), ("sem_grau", 55)]),
    ("Grâu: înființare după prășitoare", "După floarea-soarelui, soia sau porumb: totul în două săptămâni de la recoltare.",
     [("discuit", 0), ("npk", 4), ("pat", 7), ("sem_grau", 9)]),
    ("Păioase: întreținere de primăvară", "Cele două tranșe de azot, erbicidatul și tratamentele până la înspicare.",
     [("azot1", 0), ("erb_cereale", 30), ("azot2", 42), ("fungicid", 65), ("fung_insect", 80)]),
    ("Rapiță: înființare", "Dezmiriștit, scarificat, fertilizat, semănat și erbicidat preemergent.",
     [("discuit", 0), ("scarificat", 8), ("npk", 22), ("pat", 27), ("sem_rapita", 31), ("erb_rapita", 33)]),
    ("Porumb: înființare de primăvară", "Pe arătura de toamnă: îngrășământ, pat germinativ, semănat și erbicidat.",
     [("npk", 0), ("pat", 22), ("sem_porumb", 28), ("erb_prasitoare", 31)]),
    ("Floarea-soarelui: înființare de primăvară", "Pe arătura de toamnă: îngrășământ, pat germinativ, semănat și erbicidat.",
     [("npk", 0), ("pat", 10), ("sem_floarea", 17), ("erb_prasitoare", 20)]),
    ("Floarea-soarelui: desicare și recoltat", "Desicarea și, la zece zile, recoltatul.", [("desicare", 0), ("rec_floarea", 10)]),
    ("Păioase: recoltat și eliberat terenul", "Recoltat, balotat paiele, strâns baloții și dezmiriștit.",
     [("rec_grau", 0), ("paie", 5), ("transport_baloti", 9), ("discuit", 14)]),
    ("Lucernă, o coasă", "Cositul, greblatul, balotatul și transportul baloților la o coasă de lucernă.",
     [("cosit", 0), ("greblat", 2), ("balotat", 3), ("transport_baloti", 5)]),
]

# ─── Terenurile (T93): în jurul satului Lingura, raionul Cantemir (cheie, număr cadastral) ───
# Contururile sunt în seeds/seasons/terenuri.json, trase după imaginea din satelit pe blocurile de arabil
# din jurul satelor Lingura, Popovca, Crăciun, Cîrpești și Tartaul: 37 de terenuri, ~1.980 ha.
FIELD_KEYS = [
    # Lingura
    ("LN", "2925101.001.01"), ("LV", "2925101.004.01"), ("LD", "2925101.005.01"), ("LP", "2925101.006.01"),
    ("LT", "2925101.007.01"), ("LPo", "2925101.008.01"), ("LI", "2925101.009.01"), ("LS", "2925101.010.01"),
    ("LM", "2925101.011.01"), ("LH", "2925101.012.01"), ("LHm", "2925101.013.01"), ("LC", "2925101.014.01"),
    # Popovca
    ("PD", "2925102.001.01"), ("PF", "2925102.002.01"), ("PL", "2925102.003.01"), ("PP", "2925102.004.01"),
    ("PH", "2925102.005.01"),
    # Crăciun
    ("CD", "2925103.001.01"), ("CP", "2925103.002.01"), ("CG", "2925103.003.01"), ("CF", "2925103.004.01"),
    ("CH", "2925103.005.01"),
    # Cîrpești
    ("KV", "2925301.101.01"), ("KS", "2925301.102.01"),
    # Tartaul
    ("TP", "2925201.101.01"), ("TC", "2925201.102.01"), ("TD", "2925201.103.01"), ("TL", "2925201.104.01"),
    ("TS", "2925201.105.01"), ("TM", "2925201.106.01"), ("TR", "2925201.107.01"), ("TF", "2925201.108.01"),
    ("TSe", "2925201.109.01"), ("TV", "2925201.110.01"), ("TH", "2925201.111.01"),
    ("VE", "2925101.002.01"), ("VV", "2925101.003.01"),  # viile: fără culturi de câmp
]
# Terenurile din prima variantă a fermei (T85), împrăștiate prin tot raionul: seed-ul le scoate din bază.
REMOVED_FIELDS = [
    "221.002021.22332", "2925401.001.01", "2925401.002.01", "2925401.003.01", "2925501.001.01", "2925501.002.01",
    "2925501.003.01", "2925201.001.01", "2925201.002.01", "2925201.003.01", "2925301.001.01", "2925301.002.01",
    "2925301.003.01",
]
# Asolamentul: cultura fiecărui teren în 2022/23, 2023/24, 2024/25, 2025/26, 2026/27
ROTATION = {
    "LN":  ("Grâu", "Porumb", "Orz", "Rapiță", "Grâu"),                                    # Lingura - Teren agricol Nord, 8 ha
    "LV":  ("Grâu", "Porumb", "Orz", "Rapiță", "Grâu"),                                    # Lingura - După Vii, 49 ha
    "LD":  ("Grâu", "Porumb", "Grâu", "Floarea-soarelui", "Grâu"),                         # Lingura - Dealul de Vest, 58 ha
    "LP":  ("Porumb", "Floarea-soarelui", "Grâu", "Porumb", "Floarea-soarelui"),           # Lingura - La Pârâu, 51 ha
    "LT":  ("Grâu", "Rapiță", "Grâu", "Porumb", "Grâu"),                                   # Lingura - Tarlaua Mare, 85 ha
    "LPo": ("Grâu", "Porumb", "Grâu", "Floarea-soarelui", "Grâu"),                         # Lingura - Poiana, 86 ha
    "LI":  ("Grâu", "Rapiță", "Grâu", "Porumb", "Grâu"),                                   # Lingura - Între Perdele, 70 ha
    "LS":  ("Soia", "Grâu", "Floarea-soarelui", "Orz", "Porumb"),                          # Lingura - Șesul de Jos, 62 ha
    "LM":  ("Floarea-soarelui", "Grâu", "Porumb", "Grâu", "Floarea-soarelui"),             # Lingura - Marginea Satului, 36 ha
    "LH":  ("Porumb", "Grâu", "Floarea-soarelui", "Grâu", "Porumb"),                       # Lingura - Hotarul Mare, 137 ha
    "LHm": ("Porumb", "Floarea-soarelui", "Grâu", "Porumb", "Floarea-soarelui"),           # Lingura - Hotarul Mic, 47 ha
    "LC":  ("Porumb", "Grâu", "Floarea-soarelui", "Grâu", "Porumb"),                       # Lingura - Capul Satului, 23 ha
    "PD":  ("Porumb", "Grâu", "Rapiță", "Grâu", "Porumb"),                                 # Popovca - Dealul Morii, 56 ha
    "PF":  ("Porumb", "Floarea-soarelui", "Grâu", "Porumb", "Floarea-soarelui"),           # Popovca - La Fermă, 61 ha
    "PL":  ("Orz", "Floarea-soarelui", "Grâu", "Rapiță", "Grâu"),                          # Popovca - Lotul Mare, 54 ha
    "PP":  ("Floarea-soarelui", "Grâu", "Porumb", "Grâu", "Rapiță"),                       # Popovca - Lângă Pădure, 118 ha
    "PH":  ("Rapiță", "Grâu", "Floarea-soarelui", "Grâu", "Porumb"),                       # Popovca - Hotarul Hîrtopului, 60 ha
    "CD":  ("Floarea-soarelui", "Grâu", "Porumb", "Grâu", "Rapiță"),                       # Crăciun - La Drum, 34 ha
    "CP":  ("Lucernă", "Lucernă", "Lucernă", "Lucernă", "Lucernă"),                        # Crăciun - Sub Pădure, 45 ha
    "CG":  ("Grâu", "Rapiță", "Grâu", "Porumb", "Grâu"),                                   # Crăciun - Grădina Mare, 29 ha
    "CF":  ("Floarea-soarelui", "Grâu", "Orz", "Porumb", "Grâu"),                          # Crăciun - Fâșiile de Sus, 56 ha
    "CH":  ("Grâu", "Porumb", "Grâu", "Floarea-soarelui", "Grâu"),                         # Crăciun - Hotarul de Est, 61 ha
    "KV":  ("Soia", "Grâu", "Floarea-soarelui", "Orz", "Porumb"),                          # Cîrpești - Hotarul de Vest, 46 ha
    "KS":  ("Floarea-soarelui", "Grâu", "Porumb", "Grâu", "Floarea-soarelui"),             # Cîrpești - Sub Sat, 59 ha
    "TP":  ("Grâu", "Porumb", "Grâu", "Floarea-soarelui", "Grâu"),                         # Tartaul - Podiș, 131 ha
    "TC":  ("Grâu", "Porumb", "Soia", "Grâu", "Floarea-soarelui"),                         # Tartaul - Colțul Perdelei, 30 ha
    "TD":  ("Orz", "Floarea-soarelui", "Grâu", "Rapiță", "Grâu"),                          # Tartaul - Dealul Viilor, 60 ha
    "TL":  ("Rapiță", "Grâu", "Floarea-soarelui", "Grâu", "Porumb"),                       # Tartaul - Drumul Lingurii, 50 ha
    "TS":  ("Floarea-soarelui", "Grâu", "Porumb", "Grâu", "Floarea-soarelui"),             # Tartaul - La Stână, 66 ha
    "TM":  ("Grâu", "Porumb", "Soia", "Grâu", "Floarea-soarelui"),                         # Tartaul - Tarlaua din Mijloc, 51 ha
    "TR":  ("Porumb", "Floarea-soarelui", "Grâu", "Porumb", "Floarea-soarelui"),           # Tartaul - Lângă Râpă, 49 ha
    "TF":  ("Orz", "Floarea-soarelui", "Grâu", "Rapiță", "Grâu"),                          # Tartaul - La Fântână, 29 ha
    "TSe": ("Floarea-soarelui", "Grâu", "Porumb", "Grâu", "Rapiță"),                       # Tartaul - Șesul Mare, 49 ha
    "TV":  ("Grâu", "Porumb", "Orz", "Rapiță", "Grâu"),                                    # Tartaul - Lângă Vale, 37 ha
    "TH":  ("Porumb", "Grâu", "Rapiță", "Grâu", "Porumb"),                                 # Tartaul - Hotarul de Vest, 29 ha
}
IRRIGATED = {"LP", "LS"}  # lângă pârâu, cu pivot: culturile de primăvară suferă mai puțin de secetă
# cultura compromisă: (teren, an de recoltă) → (data închiderii, notă)
COMPROMISED = {("TC", 2024): (date(2024, 8, 12), "Porumb compromis de secetă: fără știuleți, tocat și încorporat în sol.")}

# Producția: medie și abatere (t/ha) într-un an normal, apoi cum a fost fiecare an
YIELD = {"Grâu": (4.3, 0.3), "Orz": (4.0, 0.25), "Rapiță": (2.7, 0.2), "Floarea-soarelui": (2.2, 0.18), "Porumb": (5.2, 0.45), "Soia": (2.2, 0.2)}
EXPECTED = {"Grâu": 4.5, "Orz": 4.2, "Rapiță": 2.8, "Floarea-soarelui": 2.3, "Porumb": 5.5, "Soia": 2.4, "Lucernă": 7.0}
YEAR_FACTOR = {
    2023: {"Porumb": 0.95, "Floarea-soarelui": 0.97, "Grâu": 1.03, "Orz": 1.02},
    2024: {"Grâu": 0.95, "Orz": 0.97, "Rapiță": 0.90, "Porumb": 0.48, "Floarea-soarelui": 0.62, "Soia": 0.75, "Lucernă": 0.75},
    2025: {"Grâu": 0.98, "Rapiță": 0.80, "Porumb": 0.82, "Floarea-soarelui": 0.86, "Soia": 0.95, "Lucernă": 0.92},
    2026: {"Grâu": 1.08, "Orz": 1.05, "Rapiță": 1.05, "Porumb": 1.10, "Lucernă": 1.05},
}
SEASON_NOTES = {
    2023: "An apropiat de normal: motorină și îngrășăminte scumpe în toamna lui 2022, primăvară ploioasă, producții bune la păioase.",
    2024: "Secetă severă din iunie până în august: porumbul și floarea-soarelui mult sub plan, o coasă de lucernă mai puțin.",
    2025: "Înghețul târziu din aprilie a rărit rapița; vară uscată, toamnă bună la recoltat.",
    2026: "An bun la păioase și la porumb; grindină pe 18 mai peste floarea-soarelui de pe Podiș, la Tartaul.",
    2027: "În curs: rapița și păioasele sunt semănate, arăturile de toamnă aproape gata.",
}
# zile față de calendarul obișnuit al recoltatului (seceta grăbește coacerea)
HARVEST_SHIFT = {2023: 2, 2024: -8, 2025: -3, 2026: 0, 2027: 0}
LUCERNE_CUTS = {  # (lună, zi, t/ha) pe coase
    2023: [(5, 24, 1.9), (7, 6, 1.6), (8, 18, 1.2)],  # primul an de producție
    2024: [(5, 10, 2.5), (6, 18, 1.9), (8, 2, 1.3)],
    2025: [(5, 12, 2.4), (6, 20, 2.0), (7, 30, 1.5), (9, 10, 1.1)],
    2026: [(5, 11, 2.5), (6, 19, 2.1), (7, 29, 1.6), (9, 9, 1.2)],
}

# ─── Vânzări: preț la recoltare (lei/t) pe ani și tranșe (când, parte, factor de preț) ───
SALE_PRICE = {
    "r_grau": {2023: 3250, 2024: 3500, 2025: 3400, 2026: 3450},
    "r_orz": {2023: 2850, 2024: 3150, 2025: 3050, 2026: 3200},
    "r_rapita": {2023: 7400, 2024: 8500, 2025: 8600, 2026: 9300},
    "r_floarea": {2023: 6600, 2024: 9600, 2025: 8700, 2026: 8900},
    "r_porumb": {2023: 3000, 2024: 3700, 2025: 3500, 2026: 3750},
    "r_soia": {2023: 7700, 2024: 8100, 2025: 7300, 2026: 7900},
    "r_lucerna": {2023: 2300, 2024: 2900, 2025: 2600, 2026: 2500},
    "paie": {2023: 550, 2024: 800, 2025: 650, 2026: 620},
}
# „h”: din câmp, la N zile după fiecare zi de recoltare; altfel (lună, zi, an în plus). Ultima tranșă ia restul.
TRANCHES = {
    "r_grau": [("h", 1, 0.45, 1.00), ((9, 20, 0), 0.20, 1.04), ((11, 14, 0), 0.20, 1.08), ((2, 12, 1), 0.15, 1.12)],
    "r_orz": [("h", 1, 0.60, 1.00), ((8, 22, 0), 0.40, 1.04)],
    "r_rapita": [("h", 2, 0.65, 1.00), ((7, 24, 0), 0.35, 1.03)],
    "r_floarea": [("h", 2, 0.50, 1.00), ((10, 24, 0), 0.30, 1.05), ((1, 20, 1), 0.20, 1.10)],
    "r_porumb": [("h", 3, 0.40, 1.00), ((11, 20, 0), 0.30, 1.04), ((3, 10, 1), 0.30, 1.09)],
    "r_soia": [("h", 3, 1.00, 1.00)],
    "r_lucerna": [("h", 7, 0.40, 1.00), ("h", 25, 0.40, 1.03), ((1, 15, 1), 0.20, 1.12)],
    "paie": [((8, 16, 0), 0.50, 1.00), ((10, 2, 0), 0.30, 1.06), ((12, 10, 0), 0.20, 1.12)],
}


# ─── Vremea ──────────────────────────────────────────────────────────────────
@dataclass
class Day:
    tmean: float
    amp: float
    rain: float
    code: int
    humidity: int
    wind: float
    cloud: int


WEATHER_LABELS = {0: "Senin", 1: "Mai mult senin", 2: "Parțial noros", 3: "Înnorat", 45: "Ceață", 61: "Ploaie slabă",
                  63: "Ploaie", 65: "Ploaie puternică", 71: "Ninsoare slabă", 73: "Ninsoare", 80: "Averse slabe",
                  81: "Averse", 95: "Furtună", 96: "Furtună cu grindină"}
RAIN_PROB = {1: .22, 2: .22, 3: .25, 4: .28, 5: .30, 6: .28, 7: .20, 8: .16, 9: .20, 10: .25, 11: .29, 12: .27}
# cum a fost anul: (an, lună) → (factor pentru ploaie, grade în plus)
CLIMATE = {
    (2022, 9): (0.7, 0.5), (2022, 10): (0.6, 1.0),
    (2023, 4): (1.3, -0.5), (2023, 5): (1.2, 0.0),
    (2024, 6): (0.45, 2.5), (2024, 7): (0.35, 3.0), (2024, 8): (0.4, 2.5), (2024, 9): (0.7, 1.5),
    (2025, 5): (0.75, 0.5), (2025, 6): (0.7, 1.5), (2025, 7): (0.7, 1.5), (2025, 9): (0.8, 0.5),
    (2026, 4): (1.3, 0.0),
}


def build_weather():
    rng = random.Random(8501)
    days, anomaly, wet = {}, 0.0, False
    d = START - timedelta(days=1)
    while d <= TODAY + timedelta(days=30):
        doy = d.timetuple().tm_yday
        rain_factor, warmer = CLIMATE.get((d.year, d.month), (1.0, 0.0))
        anomaly = 0.72 * anomaly + rng.gauss(0, 2.0)
        tmean = 11.0 + 12.5 * math.sin(2 * math.pi * (doy - 110) / 365) + anomaly + warmer
        amp = 4.5 + 2.5 * math.sin(2 * math.pi * (doy - 110) / 365) + rng.uniform(-1, 1)
        p = (RAIN_PROB[d.month] + (0.18 if wet else 0)) * rain_factor
        rain = round(min(rng.expovariate(1 / 5.0), 45), 1) if rng.random() < p else 0.0
        wet = rain > 0
        cloud = min(100, int(rng.uniform(55, 100))) if rain else int(rng.choice([5, 15, 30, 45, 70, 90]))
        if rain:
            if tmean < 0.5:
                code = 73 if rain > 4 else 71
            elif d.month in (5, 6, 7, 8) and rain > 8:
                code = 95 if rain > 18 else 81
            else:
                code = 65 if rain > 10 else (63 if rain > 3 else 61)
        elif d.month in (11, 12, 1) and cloud >= 70 and rng.random() < 0.3:
            code = 45
        else:
            code = 0 if cloud < 10 else 1 if cloud < 25 else 2 if cloud < 60 else 3
        humidity = int(max(30, min(98, 62 + (20 if rain else 0) + 14 * math.cos(2 * math.pi * (doy - 15) / 365) + rng.uniform(-8, 8))))
        wind = round(max(3, rng.gammavariate(3, 4.2)), 1)
        days[d] = Day(round(tmean, 1), round(max(2, amp), 1), rain, code, humidity, wind, cloud)
        d += timedelta(days=1)
    # înghețul târziu din aprilie 2025, grindina din 18 mai 2026 și începutul uscat al lui decembrie 2026
    for n, t in ((7, 1.5), (8, -1.0), (9, 0.5)):
        days[date(2025, 4, n)] = Day(t, 6.0, 0.0, 0, 55, 14.0, 5)
    days[date(2026, 5, 18)] = Day(17.5, 5.0, 31.0, 96, 90, 34.0, 100)
    for n in range(1, 12):
        x = date(2026, 12, n)
        days[x] = Day(round(2.5 + (n % 4) * 0.5, 1), 3.5, 0.0, 2 if n % 2 else 3, 78, 11.0, 50)
    return days


WEATHER = build_weather()


def workable(d, kind, real):
    if not real:
        return True
    w, prev = WEATHER[d], WEATHER[d - timedelta(days=1)]
    if kind == "harvest":
        return w.rain < 1 and prev.rain < 6
    if kind == "hay":
        return w.rain < 1 and prev.rain < 4
    if kind == "spray":
        return w.rain < 0.5 and w.wind < 24
    return w.rain < 4 and prev.rain < 12 and w.tmean > -2


def window(d, kind):
    m = d.month
    if kind == "harvest" and m in (6, 7, 8):
        return time(10, 0), time(20, 30)
    if m in (5, 6, 7, 8):
        return time(7, 0), time(19, 0)
    if m in (4, 9):
        return time(7, 30), time(18, 30)
    if m in (3, 10):
        return time(8, 0), time(17, 30)
    return time(8, 0), time(16, 30)


# ─── Terenuri ────────────────────────────────────────────────────────────────
@dataclass
class Field:
    key: str
    name: str
    cadastral: str
    area: float
    geometry: dict
    lat: float
    lon: float


def load_fields():
    rows = {r["cadastral"]: r for r in json.loads((HERE / "terenuri.json").read_text(encoding="utf-8"))}
    return [Field(key, rows[c]["name"], c, rows[c]["area"], rows[c]["geometry"], rows[c]["lat"], rows[c]["lon"]) for key, c in FIELD_KEYS]


FIELDS = load_fields()
FIELD = {f.key: f for f in FIELDS}


# ─── Lucrări ─────────────────────────────────────────────────────────────────
@dataclass
class Crew:
    role: str
    machine: str
    implement: str | None
    operator: str


@dataclass
class FieldCrop:
    id: int
    field: Field
    season: int
    year: int
    crop: str
    prev: str | None
    planted_at: date | None = None
    harvested_at: date | None = None
    production: float = 0.0
    recorded_at: datetime | None = None
    status: str = "open"
    closed_at: date | None = None
    notes: str = ""


@dataclass
class Op:
    id: int
    field: Field
    fc: FieldCrop
    tpl: str
    earliest: datetime
    area: float
    seq: int
    rate_factor: float = 1.0
    fuel_factor: float = 1.0
    use_factor: float = 1.0
    abandon: bool = False
    overdue: bool = False
    force_option: int | None = None
    group: int | None = None
    crews: list = dc_field(default_factory=list)
    rate: float = 0.0
    planned: list = dc_field(default_factory=list)
    sessions: list = dc_field(default_factory=list)
    status: str = "planned"
    notes: list = dc_field(default_factory=list)
    completion_notes: str = ""
    review_session: int | None = None

    @property
    def t(self):
        return TEMPLATES[self.tpl]

    @property
    def hours(self):
        return self.area / self.rate


OPS: list[Op] = []
FCS: list[FieldCrop] = []
SPLIT_HOURS = 30  # peste atâtea ore cu un singur echipaj, lucrarea se împarte pe două
GROUPS = [0]


def add_op(rng, fc, tpl, d, spread=3, **kw):
    """Adaugă lucrarea (sau cele două jumătăți, pe terenurile mari) în jurul zilei `d`."""
    d = max(START, d + timedelta(days=rng.randint(-spread, spread)))
    if d > HORIZON:
        return []
    t, area = TEMPLATES[tpl], fc.field.area
    parts = [(area, None)]
    if len(t.options) >= 2 and t.options[0][1] != t.options[1][1] and area / t.options[0][2] > SPLIT_HOURS:
        share = t.options[0][2] / (t.options[0][2] + t.options[1][2])
        first = round(area * share, 2)
        parts = [(first, 0), (round(area - first, 2), 1)]
    group = None
    if len(parts) > 1:
        GROUPS[0] += 1
        group = GROUPS[0]
    created = []
    for n, (part, option) in enumerate(parts, start=1):
        op = Op(len(OPS) + 1, fc.field, fc, tpl, at(d, 7), part, len(OPS), rate_factor=rng.uniform(0.9, 1.08),
                fuel_factor=rng.uniform(0.93, 1.07), force_option=option, group=group, **kw)
        if group:
            op.notes.append(f"Lucrare împărțită pe două echipaje ({n}/2).")
        OPS.append(op)
        created.append(op)
    return created


def md(year, month, day):
    return date(year, month, day)


def plan_small_grain(rng, fc, wheat):
    y, prev = fc.year, fc.prev
    if prev in ("Porumb",):
        base = md(y - 1, 10, 12)
        add_op(rng, fc, "discuit", base, 2)
        add_op(rng, fc, "npk", base + timedelta(days=4), 1)
        add_op(rng, fc, "pat", base + timedelta(days=7), 1)
        sow = base + timedelta(days=9)
    elif prev in ("Floarea-soarelui", "Soia"):
        base = md(y - 1, 9, 18) if prev == "Floarea-soarelui" else md(y - 1, 9, 30)
        add_op(rng, fc, "discuit", base, 2)
        add_op(rng, fc, "npk", base + timedelta(days=7), 1)
        add_op(rng, fc, "pat", base + timedelta(days=11), 1)
        sow = base + timedelta(days=14)
    else:  # după păioase sau rapiță: miriștea se discuiește vara și încă o dată înainte de semănat
        add_op(rng, fc, "discuit", md(y - 1, 8, 6), 4)
        add_op(rng, fc, "discuit", md(y - 1, 9, 9), 3)
        add_op(rng, fc, "npk", md(y - 1, 9, 20), 2)
        add_op(rng, fc, "pat", md(y - 1, 9, 26), 2)
        sow = md(y - 1, 10, 2) if wheat else md(y - 1, 9, 29)
    add_op(rng, fc, "sem_grau" if wheat else "sem_orz", sow, 1)
    # grâul semănat devreme se erbicidează adesea din toamnă; restul, primăvara
    autumn_herbicide = sow.month == 10 and sow.day < 8 and rng.random() < 0.5
    if autumn_herbicide:
        add_op(rng, fc, "erb_cereale", md(y - 1, 11, 6), 4)
    add_op(rng, fc, "azot1", md(y, 3, 4), 4)
    if not autumn_herbicide:
        add_op(rng, fc, "erb_cereale", md(y, 4, 5))
    if wheat and rng.random() < 0.6:
        add_op(rng, fc, "azot2", md(y, 4, 17))
    add_op(rng, fc, "fungicid", md(y, 5, 9))
    if wheat and rng.random() < 0.5:
        add_op(rng, fc, "fung_insect", md(y, 5, 27), 2)
    shift = timedelta(days=HARVEST_SHIFT[y])
    harvest = (md(y, 7, 6) if wheat else md(y, 6, 25)) + shift
    add_op(rng, fc, "rec_grau" if wheat else "rec_orz", harvest, 2)
    if rng.random() < 0.45:
        add_op(rng, fc, "paie", harvest + timedelta(days=6), 1)
        add_op(rng, fc, "transport_baloti", harvest + timedelta(days=10), 1)


def plan_rape(rng, fc):
    y = fc.year
    first = fc.season == 1  # ferma e preluată la 1 august 2022: pregătirea începe imediat
    add_op(rng, fc, "discuit", md(y - 1, 8, 2) if first else md(y - 1, 7, 22), 0 if first else 3)
    add_op(rng, fc, "scarificat", md(y - 1, 8, 5) if first else md(y - 1, 7, 30), 0 if first else 2)
    add_op(rng, fc, "npk", md(y - 1, 8, 15), 1)
    add_op(rng, fc, "pat", md(y - 1, 8, 19), 1)
    add_op(rng, fc, "sem_rapita", md(y - 1, 8, 23), 1)
    add_op(rng, fc, "erb_rapita", md(y - 1, 8, 27), 0)
    add_op(rng, fc, "insecticid", md(y - 1, 10, 6))
    add_op(rng, fc, "azot1", md(y, 2, 27))
    add_op(rng, fc, "azot2", md(y, 3, 24))
    add_op(rng, fc, "insecticid", md(y, 4, 8), 2)
    add_op(rng, fc, "fungicid", md(y, 4, 24), 2)
    add_op(rng, fc, "rec_rapita", md(y, 6, 28) + timedelta(days=HARVEST_SHIFT[y]), 2)


def plan_row_crop(rng, fc):
    y, crop, prev = fc.year, fc.crop, fc.prev
    if prev in ("Grâu", "Orz", "Rapiță", None):
        add_op(rng, fc, "discuit", md(y - 1, 8, 8) if fc.season == 1 else md(y - 1, 7, 28), 3)
        add_op(rng, fc, "arat", md(y - 1, 10, 24), 9)
    else:  # după prășitoare: arat după recoltare
        add_op(rng, fc, "arat", md(y - 1, 11, 5), 6)
    small = fc.field.area < 140  # prașila doar pe terenurile unde ajunge o singură prășitoare
    if crop == "Porumb":
        add_op(rng, fc, "npk", md(y, 3, 22))
        add_op(rng, fc, "pat", md(y, 4, 14), 2)
        add_op(rng, fc, "sem_porumb", md(y, 4, 19), 2)
        add_op(rng, fc, "erb_prasitoare", md(y, 4, 23), 1)
        add_op(rng, fc, "azot2", md(y, 5, 27))
        if small:
            add_op(rng, fc, "prasit", md(y, 6, 3))
        if (fc.field.key, y) not in COMPROMISED:
            add_op(rng, fc, "rec_porumb", md(y, 10, 3) + timedelta(days=HARVEST_SHIFT[y] * 2), 3)
    elif crop == "Floarea-soarelui":
        add_op(rng, fc, "npk", md(y, 3, 26))
        add_op(rng, fc, "pat", md(y, 4, 5), 2)
        add_op(rng, fc, "sem_floarea", md(y, 4, 11), 2)
        add_op(rng, fc, "erb_prasitoare", md(y, 4, 15), 1)
        if small:
            add_op(rng, fc, "prasit", md(y, 5, 22))
        if rng.random() < 0.55 or fc.field.key == "TP":
            add_op(rng, fc, "fungicid", md(y, 6, 14))
        shift = timedelta(days=HARVEST_SHIFT[y])
        add_op(rng, fc, "desicare", md(y, 8, 29) + shift, 1)
        add_op(rng, fc, "rec_floarea", md(y, 9, 9) + shift, 2)
    else:  # soia
        add_op(rng, fc, "pat", md(y, 4, 22), 2)
        add_op(rng, fc, "sem_soia", md(y, 4, 27), 1)
        add_op(rng, fc, "erb_prasitoare", md(y, 4, 30), 0)
        add_op(rng, fc, "fungicid", md(y, 6, 20))
        add_op(rng, fc, "rec_soia", md(y, 9, 24) + timedelta(days=HARVEST_SHIFT[y]), 2)


def plan_lucerne(rng, fc):
    y = fc.year
    if fc.season == 1:  # înființată în august 2022
        add_op(rng, fc, "discuit", md(2022, 8, 3), 0)
        add_op(rng, fc, "npk", md(2022, 8, 12), 1)
        add_op(rng, fc, "pat", md(2022, 8, 22), 1)
        add_op(rng, fc, "sem_lucerna", md(2022, 8, 26), 1)
    else:
        add_op(rng, fc, "npk", md(y, 3, 14))
    for month, day, _ in LUCERNE_CUTS.get(y, []):
        cut = md(y, month, day) + timedelta(days=rng.randint(-2, 2))
        add_op(rng, fc, "cosit", cut, 0)
        add_op(rng, fc, "greblat", cut + timedelta(days=2), 0)
        add_op(rng, fc, "balotat", cut + timedelta(days=3), 0)
        add_op(rng, fc, "transport_baloti", cut + timedelta(days=5), 0)


def find_op(tpl, key, year, nth=0):
    return [o for o in OPS if o.tpl == tpl and o.field.key == key and o.fc.year == year][nth]


def plan_crops():
    rng = random.Random(8503)
    for s, year in enumerate(YEARS, start=1):
        for key, crops in ROTATION.items():
            fc = FieldCrop(len(FCS) + 1, FIELD[key], s, year, crops[s - 1], crops[s - 2] if s > 1 else None)
            FCS.append(fc)
            if fc.crop in ("Grâu", "Orz"):
                plan_small_grain(rng, fc, fc.crop == "Grâu")
            elif fc.crop == "Rapiță":
                plan_rape(rng, fc)
            elif fc.crop == "Lucernă":
                plan_lucerne(rng, fc)
            else:
                plan_row_crop(rng, fc)

    # ce n-a mers ca la carte
    x = find_op("discuit", "LT", 2023)
    x.fuel_factor, x.completion_notes = 1.31, "Consum mare de motorină: miriște înaltă și sol uscat, tare."
    x = find_op("sem_grau", "LT", 2025)
    x.rate_factor, x.completion_notes = 0.66, "Mult mai lent decât estimarea: sol uscat și bulgăros după secetă, viteză redusă la semănat."
    x = find_op("arat", "LT", 2026)
    x.fuel_factor, x.completion_notes = 1.34, "Consum mare de motorină: teren tasat și umed, filtrul de aer înfundat."
    x = find_op("pat", "LP", 2026)
    x.rate_factor, x.completion_notes = 0.62, "Mult mai lent decât estimarea: bulgări mari după iarna uscată, a trebuit trecut de două ori pe colțuri."
    x = find_op("azot1", "PP", 2026)
    x.use_factor, x.completion_notes = 1.22, "Distribuitorul a dat peste doză (reglaj greșit); corectat după verificare."
    x = find_op("erb_prasitoare", "PP", 2025)
    x.use_factor, x.completion_notes = 1.15, "Suprapuneri la capete: ghidajul GPS al mașinii de erbicidat a fost oprit o parte din zi."
    find_op("fungicid", "TP", 2026).abandon = True  # după grindina din 18 mai

    # decembrie 2026: ultimele arături. Una e în lucru, două sunt planificate și una a rămas neîncepută.
    x = find_op("arat", "LP", 2027)
    x.earliest, x.force_option = at(date(2026, 12, 4), 7), 0
    x.notes.append("Amânată din noiembrie: teren prea umed după ploi.")
    find_op("arat", "LM", 2027).earliest = at(date(2026, 12, 8), 7)
    x = find_op("arat", "LC", 2027)
    x.earliest, x.force_option = at(date(2026, 12, 9), 7), 1
    x = find_op("arat", "TC", 2027)
    x.earliest, x.force_option, x.overdue = at(date(2026, 12, 2), 7), 1, True
    x.notes.append("Neîncepută: plugul Kverneland a stat două zile la schimbat cuțitele.")


plan_crops()


# ─── Programarea pe utilaje, echipamente, operatori ──────────────────────────
class Schedule:
    def __init__(self, real):
        self.real = real
        self.cursor = {}
        self.last_field = {}
        self.field_group = {}
        self.field_before = {}

    def free_at(self, key):
        return self.cursor.get(key, datetime.combine(START, time(0)))

    def available(self, key, d):
        if not self.real:
            return True
        return not any(a <= d <= b for a, b in BREAKDOWNS.get(key, []))

    def place(self, op, crews, start):
        """Zilele de lucru ale lucrării, de la `start`, pe ferestrele zilnice."""
        kind = op.t.kind
        machines = [c.machine for c in crews]
        remaining, sessions, d = op.hours, [], start.date()
        t = start
        while remaining > 1e-6:
            ws, we = window(d, kind)
            begin = max(t, datetime.combine(d, ws))
            end = datetime.combine(d, we)
            sunday_ok = kind in ("harvest", "hay") and 6 <= d.month <= 10
            if ((d.weekday() == 6 and not sunday_ok) or not workable(d, kind, self.real)
                    or not all(self.available(m, d) for m in machines) or (end - begin).total_seconds() < 3600):
                d += timedelta(days=1)
                t = datetime.combine(d, window(d, kind)[0])
                continue
            hours = min(remaining, (end - begin).total_seconds() / 3600)
            # din cinci în cinci minute, cum le-ar nota un om
            stop = begin + timedelta(minutes=max(5, round(hours * 60 / 5) * 5))
            sessions.append([begin, stop])
            remaining -= hours
            if op.abandon and self.real:
                break
            d += timedelta(days=1)
            t = datetime.combine(d, window(d, kind)[0])
        return sessions

    def field_free(self, op):
        # cele două jumătăți ale unei lucrări împărțite merg în paralel pe același teren
        if op.group and self.field_group.get(op.field.key) == op.group:
            return self.field_before[op.field.key]
        return self.free_at("field:" + op.field.key)

    def ready(self, keys, op, earliest):
        t = earliest
        for k in keys:
            free = self.free_at(k)
            if self.last_field.get(k) not in (None, op.field.key):
                free += timedelta(minutes=40)  # drumul până la alt teren
            t = max(t, free)
        return max(t, self.field_free(op))

    def commit(self, op, crews, sessions):
        end = sessions[-1][1]
        for c in crews:
            for k in (c.machine, c.implement, c.operator):
                if k:
                    self.cursor[k] = end
                    self.last_field[k] = op.field.key
        fkey = "field:" + op.field.key
        if op.group and self.field_group.get(op.field.key) == op.group:
            self.cursor[fkey] = max(self.cursor[fkey], end + timedelta(hours=12))
        else:
            self.field_before[op.field.key] = self.free_at(fkey)
            self.field_group[op.field.key] = op.group
            self.cursor[fkey] = end + timedelta(hours=12)


def crew_keys(machine, implement, operator):
    return [machine, operator] + ([implement] if implement else [])


def plan_pass():
    sched = Schedule(real=False)
    for op in sorted(OPS, key=lambda o: (o.earliest, o.seq)):
        t = op.t
        best = None
        choices = list(enumerate(t.options))
        if op.force_option is not None:
            choices = [choices[op.force_option]]
        for _, (machine, implement, rate) in choices:
            for operator in DRIVERS[machine]:
                start = sched.ready(crew_keys(machine, implement, operator), op, op.earliest)
                if best is None or start < best[0]:
                    best = (start, Crew("main", machine, implement, operator), rate)
        start, main, rate = best
        op.rate = rate * op.rate_factor
        crews = [main]
        if t.support:
            role, sup_options = t.support
            # recoltatul are nevoie de două transporturi pe suprafețele mari; restul, de unul
            wanted = 2 if role == "transport" and op.area > 15 else 1
            candidates = []
            for machine, implement in sup_options:
                for operator in DRIVERS[machine]:
                    if operator != main.operator and machine != main.machine:
                        candidates.append((sched.ready(crew_keys(machine, implement, operator), op, op.earliest), machine, implement, operator))
            used = set()
            for when, machine, implement, operator in sorted(candidates, key=lambda c: c[0]):
                if len(crews) - 1 >= wanted:
                    break
                if machine in used or operator in used or (implement and implement in used):
                    continue
                if when > start and len(crews) > 1:
                    continue  # al doilea transport doar dacă e liber de la început
                start = max(start, when)  # recoltatul nu pornește fără transport
                crews.append(Crew(role, machine, implement, operator))
                used.update(k for k in (machine, implement, operator) if k)
        op.crews = crews
        op.planned = sched.place(op, crews, start)
        sched.commit(op, crews, op.planned)


def real_pass():
    sched = Schedule(real=True)
    names = {m[0]: f"{m[4]} {m[5]}" for m in MACHINES}
    for op in sorted(OPS, key=lambda o: (o.planned[0][0], o.seq)):
        if op.overdue:
            op.sessions, op.status = [], "planned"
            continue
        keys = [k for c in op.crews for k in (c.machine, c.implement, c.operator) if k]
        start = sched.ready(keys, op, op.planned[0][0])
        sessions = sched.place(op, op.crews, start)
        sched.commit(op, op.crews, sessions)
        done = [s for s in sessions if s[0] < CUTOFF]
        if op.abandon:
            op.sessions, op.status = done, "canceled"
            op.notes.append("Abandonată după prima zi: vânt puternic, apoi ploi; fereastra de tratament a trecut.")
        elif len(done) == len(sessions):
            op.sessions, op.status = done, "completed"
        elif done:
            op.sessions, op.status = done, "in_progress"
            if len(done) >= 2:
                op.review_session = len(done) - 2
        else:
            op.sessions, op.status = [], "planned"
            op.planned = sessions  # replanificată după zilele pierdute
        delay = (sessions[0][0].date() - op.planned[0][0].date()).days
        if op.status != "planned" and delay >= 3 and not op.abandon:
            reasons = []
            for c in op.crews:
                for a, b in BREAKDOWNS.get(c.machine, []):
                    if op.planned[0][0].date() <= b and sessions[0][0].date() >= a:
                        reasons.append(f"defecțiune la {names[c.machine]}")
            op.notes.append(f"Începută cu {delay} zile întârziere" + (f" ({', '.join(reasons)})." if reasons else " din cauza vremii."))


plan_pass()
real_pass()


# ─── Recolte și culturi pe terenuri ──────────────────────────────────────────
def settle_crops():
    rng = random.Random(8504)
    by_fc = {}
    for op in OPS:
        by_fc.setdefault(op.fc.id, []).append(op)
    harvests = []  # (moment, field_crop, resursă, cantitate)
    lucerne_sown = None
    for fc in FCS:
        ops = sorted(by_fc.get(fc.id, []), key=lambda o: o.sessions[0][0] if o.sessions else o.planned[0][0])
        sown = [o for o in ops if o.t.type == "seeding" and o.status == "completed"]
        if sown:
            fc.planted_at = max(o.sessions[-1][1] for o in sown).date()
        factor = YEAR_FACTOR.get(fc.year, {}).get(fc.crop, 1.0)
        # paiele se strâng de pe terenurile balotate
        for op in ops:
            if op.tpl == "paie" and op.status == "completed":
                harvests.append((op.sessions[-1][1] + timedelta(hours=1), fc, "paie", round(op.area * rng.uniform(2.0, 2.6), 3)))
        if fc.crop == "Lucernă":
            if fc.season == 1:
                lucerne_sown = fc.planted_at
                fc.notes = "Lucernă înființată în august 2022; primul an de producție, trei coase."
            else:
                fc.planted_at = lucerne_sown
                fc.notes = f"Lucernă, anul {fc.season} de la semănat."
            total, bales = 0.0, [o for o in ops if o.tpl == "balotat" and o.status == "completed"]
            for op, (_, _, per_ha) in zip(bales, LUCERNE_CUTS.get(fc.year, [])):
                qty = round(op.area * per_ha * factor * rng.uniform(0.92, 1.08), 3)
                total = round(total + qty, 3)
                end = op.sessions[-1][1]
                harvests.append((end + timedelta(hours=1), fc, "r_lucerna", qty))
                fc.harvested_at, fc.recorded_at = end.date(), end + timedelta(hours=1)
            fc.production = total
            if date(fc.year, 10, 31) < TODAY:
                fc.status, fc.closed_at = "closed", date(fc.year, 10, 31)
            continue
        if (fc.field.key, fc.year) in COMPROMISED:
            fc.closed_at, fc.notes = COMPROMISED[(fc.field.key, fc.year)]
            fc.status = "compromised"
            continue
        rec = [o for o in ops if o.t.type == "harvesting"]
        if not rec or any(o.status != "completed" for o in rec):
            continue
        mean, sd = YIELD[fc.crop]
        yld = max(0.4, rng.gauss(mean, sd)) * factor
        if fc.field.key in IRRIGATED and fc.crop in ("Porumb", "Soia", "Floarea-soarelui"):
            yld *= 1.45 if fc.year == 2024 else 1.2
            fc.notes = "Irigat cu pivotul."
        if any(o.abandon for o in ops):
            yld = 1.55
            fc.notes = "Grindina din 18 mai 2026 și tratamentul fungicid abandonat: producție mult sub așteptări."
        end = max(o.sessions[-1][1] for o in rec)
        fc.production = round(fc.field.area * yld, 3)
        fc.harvested_at, fc.recorded_at = end.date(), end + timedelta(hours=1)
        fc.status, fc.closed_at = "closed", end.date() + timedelta(days=1)
        harvests.append((fc.recorded_at, fc, HARVEST_RES[fc.crop], fc.production))
        straw = [o for o in ops if o.tpl in ("paie", "transport_baloti") and o.status == "completed"]
        if straw:
            fc.closed_at = max(fc.closed_at, max(o.sessions[-1][1] for o in straw).date() + timedelta(days=1))
    return harvests


HARVESTS = settle_crops()


# ─── Alimentări ──────────────────────────────────────────────────────────────
def fuel_burn():
    """Litrii arși de fiecare utilaj, pe zi: (utilaj, zi) → [litri, primul început, operator]."""
    burn = {}
    for op in OPS:
        if not op.sessions:
            continue
        main_fuel = op.t.fuel * op.area * op.fuel_factor / op.hours  # L/oră
        for c in op.crews:
            lph = main_fuel if c.role == "main" else SUPPORT_LPH[c.machine]
            for s, e in op.sessions:
                h = (e - s).total_seconds() / 3600
                key = (c.machine, s.date())
                cur = burn.setdefault(key, [0.0, s, c.operator])
                cur[0] += lph * h
                if s < cur[1]:
                    cur[1], cur[2] = s, c.operator
    return burn


def machine_meters():
    """Contorul fiecărui utilaj la începutul fiecărei zile și la sfârșit."""
    worked = {}
    for op in OPS:
        for c in op.crews:
            for s, e in op.sessions:
                worked[(c.machine, s.date())] = worked.get((c.machine, s.date()), 0) + (e - s).total_seconds() / 3600
    meters, final = {}, {}
    for m in MACHINES:
        key, meter = m[0], m[8]
        for (mk, d) in sorted(k for k in worked if k[0] == key):
            meters[(mk, d)] = meter
            meter += worked[(mk, d)]
        final[key] = round(meter, 1)
    return meters, final


BURN = fuel_burn()
METERS, FINAL_METERS = machine_meters()


# ─── Mișcări de stoc ─────────────────────────────────────────────────────────
@dataclass
class Move:
    at: datetime
    res: str
    reason: str
    delta: float
    actor: str | None = MANAGER
    op: int | None = None
    fc: int | None = None
    machine: str | None = None
    price: float | None = None
    party: str = ""
    doc: str = ""
    notes: str = ""
    refuel: dict | None = None
    order: int = 0


def price_at(res, d):
    curve = PRICE_CURVES[RES_ROW[res][2]]
    for (d0, f0), (d1, f1) in zip(curve, curve[1:]):
        if d0 <= d <= d1:
            f = f0 + (f1 - f0) * (d - d0).days / max(1, (d1 - d0).days)
            return RES_ROW[res][6] * f
    return RES_ROW[res][6] * curve[-1][1]


def build_moves():
    rng = random.Random(8505)
    moves = []
    for key, name, cat, unit, minimum, qty, price, _ in RESOURCES:
        if qty:
            moves.append(Move(at(START - timedelta(days=1), 8), key, "inventory", qty, notes="Stoc inițial la preluarea fermei"))
    for op in OPS:
        if op.status != "completed":
            continue
        end = op.sessions[-1][1]
        for res, norm in op.t.norms.items():
            qty = norm * op.area * op.use_factor
            qty = round(qty * 2) / 2 if RES_ROW[res][3] in ("sac", "rolă") else round(qty, 2)
            if qty > 0:
                moves.append(Move(end, res, "consumption", -qty, op=op.id, notes="Consum la finalizarea operațiunii"))
    machine_names = {m[0]: m[1] for m in MACHINES}
    for (machine, d), (liters, first, operator) in sorted(BURN.items(), key=lambda kv: (kv[1][1], kv[0][0])):
        liters = max(10.0, round(liters * rng.uniform(0.97, 1.03)))
        when = first - timedelta(minutes=rng.choice([15, 20, 25, 30]))
        refuel = {"machine": machine, "liters": liters, "at": when, "meter": round(METERS[(machine, d)], 1), "by": operator}
        moves.append(Move(when, "motorina", "refuel", -liters, actor=operator, machine=machine,
                          notes="Alimentare " + machine_names[machine], refuel=refuel))
    for when, fc, res, qty in HARVESTS:
        crop = fc.crop if res != "paie" else "Paie"
        moves.append(Move(when, res, "harvest", qty, fc=fc.id, notes=f"Recoltă {crop} - {fc.field.name} ({season_name(fc.year)})"))
    # diferențele de la inventarul de sfârșit de an, la motorină
    for year in range(2022, TODAY.year):
        moves.append(Move(at(date(year, 12, 29), 15), "motorina", "inventory", -float(rng.randint(25, 70)),
                          notes=f"Diferență la inventarul anual {year}"))
    moves += sales(rng)
    moves += purchases(moves, rng)
    moves.sort(key=lambda m: (m.at, m.order, m.reason != "purchase"))
    return moves


def sales(rng):
    """Vânzările recoltei fiecărui an, în tranșe; ce se vinde după „azi” rămâne în stoc."""
    lots = {}
    for when, fc, res, qty in HARVESTS:
        lots.setdefault((res, fc.year), []).append((when, qty))
    out = []
    for (res, year), items in sorted(lots.items()):
        items.sort()
        total = sum(qty for _, qty in items)
        sold, base = 0.0, SALE_PRICE[res][year]
        plan = TRANCHES[res]
        for n, (rule, *rest) in enumerate(plan):
            if rule == "h":
                days, share, factor = rest
                for when, qty in items:
                    part = qty if share >= 0.999 else math.floor(qty * share * 1000) / 1000
                    out.append((at((when + timedelta(days=days)).date(), 11), res, part, base * factor * rng.uniform(0.98, 1.02)))
                    sold += part
            else:
                share, factor = rest
                when = at(date(year + rule[2], rule[0], rule[1]), 11)
                remaining = round(total - sold, 3)
                part = remaining if n == len(plan) - 1 else min(math.floor(total * share * 1000) / 1000, remaining)
                if when >= CUTOFF:
                    continue
                out.append((when, res, part, base * factor * rng.uniform(0.99, 1.01)))
                sold += part
    moves, counters = [], {}
    for when, res, qty, price in sorted(out):
        if qty <= 0 or when >= CUTOFF:
            continue
        if when.weekday() == 6:
            when += timedelta(days=1)
        counters[when.year] = counters.get(when.year, 0) + 1
        moves.append(Move(when, res, "sale", -qty, price=round(price, 2), party=BUYERS[res],
                          doc=f"FV-{when.year}-{counters[when.year]:04d}", notes="Vânzare recoltă"))
    return moves


def purchases(moves, rng):
    """Achiziții înaintea consumului: motorina în cisterne de 16–20 t, restul pe campanii."""
    out, counters = [], {}
    for key, name, cat, unit, minimum, qty0, price0, step in RESOURCES:
        if cat == "harvest":
            continue
        flows = sorted((m.at, m.delta) for m in moves if m.res == key)
        stock = 0.0
        last_buy = at(START - timedelta(days=1), 9)
        for i, (when, delta) in enumerate(flows):
            if delta < 0 and stock + delta < (3500 if cat == "fuel" else 0):
                if cat == "fuel":
                    amount = rng.choice([16000, 18000, 20000])
                else:
                    horizon = when + timedelta(days=45)
                    need = -sum(dl for w, dl in flows[i:] if dl < 0 and w <= horizon) - stock
                    amount = math.ceil(need * 1.03 / step) * step
                lead = 3 if cat == "fuel" else 7
                buy = datetime.combine((when - timedelta(days=lead)).date(), time(9, 30))
                while buy.weekday() >= 5:
                    buy -= timedelta(days=1)
                buy = max(buy, last_buy + timedelta(hours=1))
                counters[buy.year] = counters.get(buy.year, 0) + 1
                price = round(price_at(key, buy.date()) * rng.uniform(0.985, 1.015), 2)
                out.append(Move(buy, key, "purchase", amount, price=price, party=SUPPLIERS[cat],
                                doc=f"FF-{buy.year}-{counters[buy.year]:04d}", notes="Recepție de la furnizor"))
                stock += amount
                last_buy = buy
            stock += delta
    return out


MOVES = build_moves()


def ledger():
    """Soldul, costul și prețul mediu ponderat, ca în aplicație (T50)."""
    state = {k: [0.0, None] for k in RES}
    for i, m in enumerate(MOVES, start=1):
        m.id = i
        qty, avg = state[m.res]
        if m.reason == "purchase":
            unit_cost = m.price
            avg = m.price if avg is None or qty <= 0 else (qty * avg + m.delta * m.price) / (qty + m.delta)
        else:
            if avg is None:
                avg = RES_ROW[m.res][6]
            unit_cost = avg
        qty = round(qty + m.delta, 4)
        if qty < -1e-6:
            raise SystemExit(f"stoc negativ: {m.res} la {m.at}: {qty}")
        m.resulting, m.unit_cost, m.avg = qty, round(unit_cost, 4), round(avg, 4)
        state[m.res] = [qty, avg]
    return state


FINAL_STOCK = ledger()


# ─── SQL ─────────────────────────────────────────────────────────────────────
def fid(f):
    return f"pg_temp.fid({q(f.key)})"


def emit():
    out = []
    w = out.append
    w("-- Ferma pe cinci sezoane (T85, T93), generată de seeds/seasons/generate.py; nu edita manual.")
    w("-- Se încarcă cu `make seed-seasons`, după seeds/test_accounts.sql.")
    w(f"-- „Azi” pentru fermă: {TODAY.isoformat()}. Conturile rămân, terenurile fermei sunt cele din jurul Lingurii; restul datelor")
    w("-- (utilaje, echipamente, resurse, template-uri, pachete, sezoane, lucrări, stocuri, meteo) se refac de la zero.")
    w("BEGIN;")
    w("")
    w("""DO $$
DECLARE tables text;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM users WHERE email = 'operator1@agrierp.test') THEN
        RAISE EXCEPTION 'sezoane.sql: lipsesc conturile de test; rulează întâi seeds/test_accounts.sql';
    END IF;
    SELECT string_agg(quote_ident(t), ', ') INTO tables
    FROM unnest(ARRAY['ai_analyses', 'user_notifications', 'notifications', 'machine_refuels', 'field_operation_sessions', 'field_operation_crews',
        'field_operations', 'field_crops', 'seasons', 'weather_snapshots', 'stock_movements', 'implements', 'machines',
        'template_resources', 'template_machine_types', 'template_implement_types', 'template_crews', 'operation_package_steps', 'operation_packages', 'operation_templates']) AS t
    WHERE to_regclass('public.' || t) IS NOT NULL;
    EXECUTE 'TRUNCATE TABLE ' || tables || ' RESTART IDENTITY';
    UPDATE crops SET harvest_resource_id = NULL;
    DELETE FROM resources;
END $$;
""")
    w("-- ─── Oamenii: operatorii fermei (creați dacă lipsesc), tarife pe oră și program (T77) ───")
    w("CREATE TEMP TABLE farm_people (key text PRIMARY KEY, user_id bigint) ON COMMIT DROP;")
    w("SELECT setval(pg_get_serial_sequence('users', 'id'), GREATEST((SELECT MAX(id) FROM users), 1));")
    w("CREATE OR REPLACE FUNCTION pg_temp.uid(p text) RETURNS bigint LANGUAGE sql STABLE AS $f$ SELECT user_id FROM farm_people WHERE key = p $f$;")
    for key, email, first, last, phone, rate, hours in PEOPLE:
        if first:
            email = email or "operator-" + "".join(ch for ch in phone if ch.isdigit()) + "@fara-email.local"
            known = f"EXISTS (SELECT 1 FROM user_profiles WHERE phone_key = phone_key({q(phone)}))"
            w(f"INSERT INTO users (email, password_hash, role_id, email_confirmed) SELECT {q(email)}, '!', (SELECT id FROM roles WHERE code = 'operator'), FALSE WHERE NOT {known} ON CONFLICT (email) DO NOTHING;")
            w(f"INSERT INTO user_profiles (user_id, first_name, last_name, phone) SELECT id, {q(first)}, {q(last)}, {q(phone)} FROM users WHERE email = {q(email)} AND NOT {known} ON CONFLICT (user_id) DO NOTHING;")
            w(f"INSERT INTO farm_people SELECT {q(key)}, COALESCE((SELECT user_id FROM user_profiles WHERE phone_key = phone_key({q(phone)})), (SELECT id FROM users WHERE email = {q(email)}));")
        else:
            w(f"INSERT INTO farm_people SELECT {q(key)}, id FROM users WHERE email = {q(email)};")
        w(f"UPDATE user_profiles SET hourly_rate = {rate}, work_hours_per_day = {hours} WHERE user_id = pg_temp.uid({q(key)});")
    w("INSERT INTO farm_people SELECT 'manager', id FROM users WHERE email = 'manager@agrierp.test';")
    w("""DO $$
BEGIN
    IF (SELECT COUNT(*) FROM farm_people) <> """ + str(len(PEOPLE) + 1) + """ THEN
        RAISE EXCEPTION 'sezoane.sql: lipsesc conturi (rulează seeds/test_accounts.sql)';
    END IF;
    IF EXISTS (SELECT 1 FROM farm_people p JOIN users u ON u.id = p.user_id WHERE u.deleted_at IS NOT NULL) THEN
        UPDATE users SET deleted_at = NULL WHERE id IN (SELECT user_id FROM farm_people);
    END IF;
END $$;""")
    w("")

    w("-- ─── Utilaje și echipamente ───")
    rows = []
    for i, (key, name, code, typ, brand, model, year, reg, meter0, rate, notes) in enumerate(MACHINES, start=1):
        status, extra = MACHINE_STATUS.get(key, ("active", None))
        rows.append(f"({i}, {q(name)}, {q(code)}, {q(typ)}, {q(brand)}, {q(model)}, {year}, {q(reg)}, {q(MACHINE_FUEL.get(key, 'diesel'))}, "
                    f"{FINAL_METERS[key]}, {q(status)}, {q(extra or notes)}, {rate})")
    w("INSERT INTO machines (id, name, code, type, brand, model, year, registration_number, fuel_type, operating_hours, asset_status, notes, hourly_rate) VALUES\n    " + ",\n    ".join(rows) + ";")
    rows = []
    for i, (key, name, code, typ, brand, model, year, width, cap) in enumerate(IMPLEMENTS, start=1):
        rows.append(f"({i}, {q(name)}, {q(code)}, {q(typ)}, {q(brand)}, {q(model)}, {year}, {num(width, 2)}, {num(cap, 0) if cap else 'NULL'}, 'active')")
    w("INSERT INTO implements (id, name, code, type, brand, model, year, working_width, capacity, status) VALUES\n    " + ",\n    ".join(rows) + ";")
    w("")

    w("-- ─── Resurse (stocul și prețul mediu finale; istoricul e în mișcări) și culturi ───")
    rows = []
    for key, name, cat, unit, minimum, qty0, price0, _ in RESOURCES:
        qty, avg = FINAL_STOCK[key]
        rows.append(f"({RES[key]}, {q(name)}, {q(cat)}, {q(unit)}, {num(avg if avg is not None else price0)}, {num(qty)}, {minimum})")
    w("INSERT INTO resources (id, name, category, unit, price_per_unit, quantity, minimum_quantity) VALUES\n    " + ",\n    ".join(rows) + ";")
    w("INSERT INTO crops (name, code, category, yield_unit, color) VALUES\n    "
      + ",\n    ".join(f"({q(name)}, {q(code)}, {q(cat)}, 't', {q(color)})" for name, code, cat, color, _ in CROPS)
      + "\nON CONFLICT (name) DO NOTHING;")
    for crop, res in HARVEST_RES.items():
        w(f"UPDATE crops SET harvest_resource_id = {RES[res]} WHERE name = {q(crop)};")
    w("")

    w("-- ─── Template-uri: norme pe hectar (motorina doar ca normă: se scade din alimentări), tipuri de utilaje, echipaje ───")
    machine_type = {m[0]: m[3] for m in MACHINES}
    impl_type = {m[0]: m[3] for m in IMPLEMENTS}
    rows, res_rows, mt_rows, it_rows, crew_rows = [], [], [], [], []
    for key, t in TEMPLATES.items():
        tid = TPL_ID[key]
        crop_expr = f"(SELECT id FROM crops WHERE name = {q(t.crop)})" if t.crop else "NULL"
        rows.append(f"({tid}, {q(t.type)}, {q(t.name)}, {q(t.desc)}, 'ha', {crop_expr})")
        res_rows.append(f"({tid}, {RES['motorina']}, {t.fuel}, 'Normă de motorină')")
        for res, norm in t.norms.items():
            res_rows.append(f"({tid}, {RES[res]}, {norm}, '')")
        for mt in sorted({machine_type[o[0]] for o in t.options}):
            mt_rows.append(f"({tid}, {q(mt)})")
        for it in sorted({impl_type[o[1]] for o in t.options if o[1]}):
            it_rows.append(f"({tid}, {q(it)})")
        if t.support:
            role, sup = t.support
            mts = "{" + ",".join(sorted({machine_type[m] for m, _ in sup})) + "}"
            its = "{" + ",".join(sorted({impl_type[i] for _, i in sup if i})) + "}"
            crew_rows.append(f"({tid}, {q(role)}, {q(mts)}, {q(its)}, 1, {2 if role == 'transport' else 1}, 0)")
    w("INSERT INTO operation_templates (id, operation_type, name, description, unit, crop_id) VALUES\n    " + ",\n    ".join(rows) + ";")
    # T80: aceleași praguri de vreme ca în migrația 077, după tipul lucrării
    w("""UPDATE operation_templates SET weather_max_precipitation_mm = 2, weather_max_wind_kmh = 15,
       weather_min_temperature_c = 10, weather_max_temperature_c = 25
 WHERE operation_type IN ('spraying', 'herbicide_application', 'crop_treatment');
UPDATE operation_templates SET weather_max_precipitation_mm = 5, weather_min_temperature_c = 5 WHERE operation_type = 'seeding';
UPDATE operation_templates SET weather_max_precipitation_mm = 5, weather_max_wind_kmh = 30 WHERE operation_type = 'fertilization';
UPDATE operation_templates SET weather_max_precipitation_mm = 1 WHERE operation_type IN ('harvesting', 'mowing', 'raking', 'baling');
UPDATE operation_templates SET weather_max_precipitation_mm = 10, weather_min_temperature_c = 0
 WHERE operation_type IN ('plowing', 'disking', 'subsoiling', 'seedbed_preparation', 'soil_preparation', 'hoeing');""")
    w("INSERT INTO template_resources (template_id, resource_id, quantity_per_unit, notes) VALUES\n    " + ",\n    ".join(res_rows) + ";")
    w("INSERT INTO template_machine_types (template_id, machine_type) VALUES\n    " + ",\n    ".join(mt_rows) + ";")
    w("INSERT INTO template_implement_types (template_id, implement_type) VALUES\n    " + ",\n    ".join(it_rows) + ";")
    w("INSERT INTO template_crews (template_id, role, machine_types, implement_types, min_count, max_count, position) VALUES\n    " + ",\n    ".join(crew_rows) + ";")
    pkg_rows, step_rows = [], []
    for pid, (name, description, steps) in enumerate(PACKAGES, start=1):
        pkg_rows.append(f"({pid}, {q(name)}, {q(description)})")
        for position, (tpl, offset) in enumerate(steps):
            step_rows.append(f"({pid}, {position}, {TPL_ID[tpl]}, {offset})")
    w("INSERT INTO operation_packages (id, name, description) VALUES\n    " + ",\n    ".join(pkg_rows) + ";")
    w("INSERT INTO operation_package_steps (package_id, position, template_id, offset_days) VALUES\n    " + ",\n    ".join(step_rows) + ";")
    w("")

    w("-- ─── Terenuri: cele din bază, găsite după numărul cadastral; cele care lipsesc se creează ───")
    w("-- Terenurile din prima variantă a fermei (împrăștiate prin raion) se scot: ferma e acum în jurul Lingurii (T93).")
    w("DELETE FROM fields WHERE cadastral_number IN (" + ", ".join(q(c) for c in REMOVED_FIELDS) + ");")
    w("CREATE TEMP TABLE farm_fields (key text PRIMARY KEY, field_id uuid NOT NULL) ON COMMIT DROP;")
    for f in FIELDS:
        geom = json.dumps(f.geometry, separators=(",", ":"))
        w(f"INSERT INTO fields (name, cadastral_number, area_ha, geometry) SELECT {q(f.name)}, {q(f.cadastral)}, {f.area}, {q(geom)}\n"
          f" WHERE NOT EXISTS (SELECT 1 FROM fields WHERE cadastral_number = {q(f.cadastral)} AND deleted_at IS NULL);")
        w(f"INSERT INTO farm_fields SELECT {q(f.key)}, id FROM fields WHERE cadastral_number = {q(f.cadastral)} AND deleted_at IS NULL;")
    w("CREATE OR REPLACE FUNCTION pg_temp.fid(p text) RETURNS uuid LANGUAGE sql STABLE AS $f$ SELECT field_id FROM farm_fields WHERE key = p $f$;")
    w("")

    w("-- ─── Sezoane și culturi pe terenuri ───")
    rows = []
    for s, year in enumerate(YEARS, start=1):
        start = START if s == 1 else date(year - 1, 7, 15)
        last = s == len(YEARS)
        rows.append(f"({s}, {q(season_name(year))}, {q(start.isoformat())}, {'NULL' if last else q(date(year, 11, 30).isoformat())}, "
                    f"{'TRUE' if last else 'FALSE'}, {q(SEASON_NOTES[year])})")
    w("INSERT INTO seasons (id, name, start_date, end_date, is_active, notes) VALUES\n    " + ",\n    ".join(rows) + ";")
    rows = []
    for fc in FCS:
        expected = EXPECTED.get(fc.crop)
        prod = num(fc.production, 3) if fc.production else "NULL"
        rows.append(f"({fc.id}, {fid(fc.field)}, {fc.season}, (SELECT id FROM crops WHERE name = {q(fc.crop)}), {fc.field.area}, "
                    f"{q(fc.planted_at.isoformat()) if fc.planted_at else 'NULL'}, {q(fc.harvested_at.isoformat()) if fc.harvested_at else 'NULL'}, "
                    f"{prod}, {expected}, {prod}, {ts(fc.recorded_at)}, {q(fc.status)}, {q(fc.closed_at.isoformat()) if fc.closed_at else 'NULL'}, {q(fc.notes)})")
    w("INSERT INTO field_crops (id, field_id, season_id, crop_id, planted_area_ha, planted_at, harvested_at, production_total, expected_yield_per_ha,\n"
      "    harvest_recorded_quantity, harvest_recorded_at, status, closed_at, notes) VALUES\n    " + ",\n    ".join(rows) + ";")
    w("")

    w("-- ─── Lucrări, echipaje și zile de lucru (T60) ───")
    machine_id = {m[0]: i for i, m in enumerate(MACHINES, start=1)}
    impl_id = {m[0]: i for i, m in enumerate(IMPLEMENTS, start=1)}
    rows, crew_rows, sess_rows = [], [], []
    sid = 0
    for op in OPS:
        p0, p1 = op.planned[0][0], op.planned[-1][1]
        s0 = op.sessions[0][0] if op.sessions else None
        s1 = op.sessions[-1][1] if op.status == "completed" else None
        progress = 100 if op.status == "completed" else 0
        done_hours = 0.0
        sess = []
        for k, (s, e) in enumerate(op.sessions):
            done_hours += (e - s).total_seconds() / 3600
            pct = 100 if (op.status == "completed" and k == len(op.sessions) - 1) else min(99, round(done_hours / op.hours * 100))
            if op.abandon:
                pct = 35
            sess.append((s, e, pct, k == op.review_session))
        if op.status == "in_progress":
            progress = sess[-1][2]
        if op.status == "canceled":
            progress = 35
        area_done = num(op.area, 2) if op.status == "completed" else "NULL"
        rows.append(f"({op.id}, {fid(op.field)}, {TPL_ID[op.tpl]}, {ts(p0)}, {ts(p1)}, {op.area}, {q(' '.join(op.notes))}, {q(op.status)}, {op.fc.id}, "
                    f"{ts(s0)}, {ts(s1)}, {area_done}, {q(op.completion_notes)}, {progress}, {ts(p0 - timedelta(days=3))})")
        for pos, c in enumerate(op.crews):
            crew_rows.append(f"({op.id}, {q(c.role)}, {machine_id[c.machine]}, {impl_id[c.implement] if c.implement else 'NULL'}, pg_temp.uid({q(c.operator)}), {pos})")
        operator = op.crews[0].operator
        for s, e, pct, review in sess:
            sid += 1
            ended_by = "NULL" if review else f"pg_temp.uid({q(operator)})"
            sess_rows.append(f"({sid}, {op.id}, {ts(s)}, {ts(e)}, {pct}, {str(review).lower()}, {str(review).lower()}, pg_temp.uid({q(operator)}), {ended_by})")
    for chunk in range(0, len(rows), 400):
        w("INSERT INTO field_operations (id, field_id, operation_template_id, planned_start_at, planned_end_at, area_planned_ha, notes, status,\n"
          "    field_crop_id, actual_start_at, actual_end_at, area_completed_ha, completion_notes, progress_percent, created_at) VALUES\n    " + ",\n    ".join(rows[chunk:chunk + 400]) + ";")
    w("INSERT INTO field_operation_crews (field_operation_id, role, machine_id, implement_id, operator_id, position) VALUES\n    " + ",\n    ".join(crew_rows) + ";")
    w("INSERT INTO field_operation_sessions (id, field_operation_id, started_at, ended_at, progress_percent, auto_closed, needs_review, started_by, ended_by) VALUES\n    " + ",\n    ".join(sess_rows) + ";")
    w("")

    w("-- ─── Mișcări de stoc în ordine cronologică (soldul, costul și prețul mediu calculate de generator) ───")
    rows, refuel_rows = [], []
    rid = 0
    for m in MOVES:
        typ = "adjustment" if m.reason == "inventory" else ("in" if m.delta > 0 else "out")
        doc_total = r2(abs(m.delta) * m.price) if m.price is not None else None
        rows.append(f"({m.id}, {RES[m.res]}, {m.op or 'NULL'}, {q(typ)}, {q(m.reason)}, {q(m.at.date().isoformat())}, {num(m.delta)}, {num(m.resulting)}, "
                    f"{num(m.unit_cost)}, {num(r2(abs(m.delta) * m.unit_cost), 2)}, {num(m.avg)}, {q(m.party)}, {q(m.doc)}, "
                    f"{num(m.price) if m.price is not None else 'NULL'}, {num(doc_total, 2) if doc_total is not None else 'NULL'}, {q(m.notes)}, "
                    f"{m.fc or 'NULL'}, {machine_id[m.machine] if m.machine else 'NULL'}, {('pg_temp.uid(' + q(m.actor) + ')') if m.actor else 'NULL'}, {ts(m.at)})")
        if m.refuel:
            rid += 1
            r = m.refuel
            refuel_rows.append(f"({rid}, {machine_id[r['machine']]}, {RES['motorina']}, {num(r['liters'])}, {ts(r['at'])}, {r['meter']}, {m.id}, pg_temp.uid({q(r['by'])}), {ts(r['at'])})")
    for chunk in range(0, len(rows), 500):
        w("INSERT INTO stock_movements (id, resource_id, field_operation_id, movement_type, reason, operation_date, quantity_delta, resulting_quantity,\n"
          "    unit_cost, total_cost, resulting_average_price, counterparty, document_number, document_unit_price, document_total, notes,\n"
          "    field_crop_id, machine_id, actor_id, created_at) VALUES\n    " + ",\n    ".join(rows[chunk:chunk + 500]) + ";")
    for chunk in range(0, len(refuel_rows), 500):
        w("INSERT INTO machine_refuels (id, machine_id, resource_id, liters, refueled_at, hour_meter, stock_movement_id, created_by, created_at) VALUES\n    " + ",\n    ".join(refuel_rows[chunk:chunk + 500]) + ";")
    w("")

    w("-- ─── Istoricul meteo: la 6 ore pe fiecare teren cu contur (simulat, aceleași zile ploioase ca în programare) ───")
    rows = []
    d = START
    while d <= TODAY:
        x = WEATHER[d]
        rows.append(f"({q(d.isoformat())}, {x.tmean}, {x.amp}, {x.rain}, {x.code}, {q(WEATHER_LABELS[x.code])}, {x.humidity}, {x.wind}, {x.cloud})")
        d += timedelta(days=1)
    w("CREATE TEMP TABLE farm_weather (day date, tmean float8, amp float8, rain float8, code int, label text, humidity int, wind float8, cloud int) ON COMMIT DROP;")
    w("INSERT INTO farm_weather VALUES\n    " + ",\n    ".join(rows) + ";")
    w("""CREATE TEMP TABLE farm_points ON COMMIT DROP AS
SELECT f.id AS field_id, AVG((pt ->> 1)::float8) AS lat, AVG((pt ->> 0)::float8) AS lon
  FROM fields f, jsonb_array_elements(f.geometry -> 'coordinates' -> 0) AS pt
 WHERE f.deleted_at IS NULL AND f.geometry IS NOT NULL
 GROUP BY f.id;""")
    w(f"""INSERT INTO weather_snapshots (field_id, latitude, longitude, observed_at, temperature_c, condition, weather_code, humidity_percent,
    wind_speed_kmh, wind_direction_deg, precipitation_mm, cloud_cover_percent, source)
SELECT p.field_id, ROUND(p.lat::numeric, 6)::float8, ROUND(p.lon::numeric, 6)::float8, (w.day + make_interval(hours => h.hour)) AT TIME ZONE 'Europe/Chisinau',
       ROUND((w.tmean - w.amp * cos(2 * pi() * (h.hour - 4) / 24) + (46.2 - p.lat) * 2)::numeric, 1)::float8,
       w.label, w.code, LEAST(100, w.humidity + CASE WHEN h.hour IN (2, 8) THEN 8 ELSE -6 END),
       ROUND((w.wind * CASE WHEN h.hour = 14 THEN 1.25 ELSE 0.85 END)::numeric, 1)::float8,
       (EXTRACT(DOY FROM w.day)::int * 37 + h.hour * 11) % 360,
       ROUND((w.rain / 4)::numeric, 1)::float8, w.cloud, 'Open-Meteo (simulat)'
FROM farm_weather w
CROSS JOIN (VALUES (2), (8), (14), (20)) AS h(hour)
CROSS JOIN farm_points p
WHERE (w.day + make_interval(hours => h.hour)) < {q(TODAY.isoformat() + ' 09:00')}::timestamp;""")
    w("")

    w("-- ─── Secvențele, după id-urile explicite ───")
    for t in ("machines", "implements", "resources", "operation_templates", "seasons", "field_crops", "field_operations",
              "field_operation_crews", "field_operation_sessions", "stock_movements", "machine_refuels",
              "operation_packages", "operation_package_steps"):
        w(f"SELECT setval(pg_get_serial_sequence('{t}', 'id'), (SELECT COALESCE(MAX(id), 1) FROM {t}));")
    w("""
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM resources r WHERE r.quantity <> COALESCE((SELECT SUM(quantity_delta) FROM stock_movements m WHERE m.resource_id = r.id), 0)) THEN
        RAISE EXCEPTION 'sezoane.sql: stocul nu e suma mișcărilor';
    END IF;
    IF EXISTS (SELECT 1 FROM stock_movements WHERE resulting_quantity < 0) THEN
        RAISE EXCEPTION 'sezoane.sql: o mișcare lasă stocul pe minus';
    END IF;
END $$;
DROP FUNCTION pg_temp.uid(text);
DROP FUNCTION pg_temp.fid(text);
COMMIT;""")
    OUT.write_text("\n".join(out) + "\n", encoding="utf-8")


emit()


# ─── Rezumat ─────────────────────────────────────────────────────────────────
def summary():
    statuses = {}
    for o in OPS:
        statuses[o.status] = statuses.get(o.status, 0) + 1
    print(f"{OUT.name}: {len(FCS)} culturi pe terenuri, {len(OPS)} lucrări {statuses}; {sum(len(o.sessions) for o in OPS)} zile de lucru; "
          f"{sum(1 for m in MOVES if m.refuel)} alimentări; {len(MOVES)} mișcări de stoc")
    for s, year in enumerate(YEARS, start=1):
        parts = []
        for crop in ("Grâu", "Orz", "Rapiță", "Floarea-soarelui", "Porumb", "Soia", "Lucernă"):
            fcs = [fc for fc in FCS if fc.season == s and fc.crop == crop]
            if not fcs:
                continue
            area = sum(fc.field.area for fc in fcs)
            prod = sum(fc.production for fc in fcs)
            parts.append(f"{crop} {area:.0f} ha" + (f" ({prod / area:.2f} t/ha)" if prod else ""))
        print(f"  {season_name(year)}: " + ", ".join(parts))
    fuel = {}
    for m in MOVES:
        if m.refuel:
            fuel[m.at.year] = fuel.get(m.at.year, 0) + -m.delta
    print("  motorină alimentată pe ani: " + ", ".join(f"{y}: {v:,.0f} L" for y, v in sorted(fuel.items())))
    late = sum(1 for o in OPS if any(n.startswith("Începută cu") for n in o.notes))
    print(f"  întârziate: {late}; în lucru: {[(o.field.name, o.tpl) for o in OPS if o.status == 'in_progress']}")
    print(f"  planificate: {[(o.field.name, o.tpl, o.planned[0][0].isoformat()) for o in OPS if o.status == 'planned']}")
    print("  stoc final: " + ", ".join(f"{RES_ROW[k][1]} {v[0]:,.1f}" for k, v in FINAL_STOCK.items() if v[0] > 0))


summary()
