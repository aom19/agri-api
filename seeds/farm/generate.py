#!/usr/bin/env python3
"""
Ferma simulată pe un sezon întreg (T66): generează seeds/farm/ferma.sql.

O fermă de ~420 ha lângă Cantemir: 36 de parcele (fâșii lungi, alăturate, ca pe tarlalele reale),
5 culturi în asolament, 8 utilaje, 14 echipamente, 6 operatori. Sezonul 2025/2026 e complet, de la
discuitul din august 2025 la vânzarea porumbului în noiembrie 2026; sezonul 2026/2027 are lucrările
de toamnă (rapiță și grâu semănate, arături pentru culturile de primăvară), cu o arătură în lucru
și câteva planificate după „azi” (TODAY).

Lucrările sunt programate pe utilaje, echipamente și operatori, pe zile de lucru (T60), de două ori:
o dată planificat (fără vreme și defecțiuni), apoi „real”, cu ploile din istoricul meteo simulat și
cu două defecțiuni. Diferența dă întârzierile. Pe lângă ele:
  - alimentări zilnice (T59/T62): utilajul e alimentat dimineața cu cât arde în ziua aceea;
  - consumul la finalizare după normă (T63), fără motorină; o lucrare peste normă la motorină și
    una peste normă la îngrășământ;
  - o lucrare abandonată după prima zi, una mult mai lentă decât estimarea;
  - achiziții de motorină, îngrășăminte, semințe și pesticide la prețuri care se schimbă în timp,
    vânzări ale recoltei, paie ca produs secundar, tarife pe oră (T77);
  - istoric meteo la 6 ore pe fiecare teren.

Stocul, costul și prețul mediu ponderat sunt calculate aici, în ordine cronologică, la fel ca în
aplicație (T50): achizițiile mută prețul mediu, celelalte mișcări ies la prețul mediu de atunci.

Determinist: același fișier la fiecare rulare. Rulează: python3 seeds/farm/generate.py
Se încarcă cu `make seed-farm` (vezi seeds/README.md), după seeds/test_accounts.sql.
"""
import math
import random
import uuid
from dataclasses import dataclass, field as dc_field
from datetime import date, datetime, time, timedelta
from pathlib import Path
from zoneinfo import ZoneInfo

OUT = Path(__file__).resolve().parent / "ferma.sql"
TZ = ZoneInfo("Europe/Chisinau")
TODAY = date(2026, 12, 6)  # „azi” pentru ferma simulată; fix, ca fișierul să fie determinist
CUTOFF = datetime.combine(TODAY, time(0, 0))  # nimic nu s-a lucrat azi
START = date(2025, 8, 1)
NS = uuid.UUID("6f1d7c1e-66aa-4c66-9a66-000000000066")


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


# ─── Oameni ──────────────────────────────────────────────────────────────────
# Operatorii 1–3 și managerul sunt conturile de test (seeds/test_accounts.sql); 4–6 sunt operatori
# fără cont utilizabil, ca pe o fermă reală. (cheie, e-mail, prenume, nume, telefon, lei/oră, ore/zi)
PEOPLE = [
    ("op1", "operator1@agrierp.test", None, None, None, 105, 9),
    ("op2", "operator2@agrierp.test", None, None, None, 115, 10),
    ("op3", "operator3@agrierp.test", None, None, None, 95, 9),
    ("op4", "gheorghe.lungu@fara-email.local", "Gheorghe", "Lungu", "+37369200004", 100, 9),
    ("op5", "nicolae.cebotari@fara-email.local", "Nicolae", "Cebotari", "+37369200005", 80, 9),
    ("op6", "andrei.bivol@fara-email.local", "Andrei", "Bivol", "+37369200006", 85, 9),
]
MANAGER = "manager"

# ─── Utilaje: cheie, nume, cod, tip, marcă, model, an, nr., contor inițial, lei/oră (fără motorină)
MACHINES = [
    ("jd", "TR-JOHNDEERE-8R340-01", "MCH-0001", "tractor", "John Deere", "8R 340", 2020, "CT-AG-101", 4180.0, 420, "Tractor greu: arat și discuit"),
    ("case", "TR-CASEIH-PUMA240-02", "MCH-0002", "tractor", "Case IH", "Puma 240", 2019, "CT-AG-102", 5320.0, 330, "Arat, pregătirea patului germinativ, semănat"),
    ("fendt", "TR-FENDT-724VARIO-03", "MCH-0003", "tractor", "Fendt", "724 Vario", 2021, "CT-AG-103", 3010.0, 320, "Semănat și fertilizat"),
    ("nh", "TR-NEWHOLLAND-T6180-04", "MCH-0004", "tractor", "New Holland", "T6.180", 2016, "CT-AG-104", 7450.0, 230, "Cosit, balotat, aprovizionare"),
    ("claas", "CB-CLAAS-LEXION760-01", "MCH-0005", "combine", "Claas", "Lexion 760", 2018, "CT-AG-105", 2890.0, 950, "Combina principală"),
    ("axial", "CB-CASEIH-AF7150-02", "MCH-0006", "combine", "Case IH", "Axial-Flow 7150", 2015, "CT-AG-106", 4100.0, 800, "Porumb și floarea-soarelui"),
    ("hardi", "SP-HARDI-RUBICON-01", "MCH-0007", "sprayer", "Hardi", "Rubicon 9000", 2022, "CT-AG-107", 1350.0, 300, "Erbicidat și tratamente"),
    ("man", "ST-MAN-TGS-01", "MCH-0008", "small_truck", "MAN", "TGS 18.360", 2017, "CT-AG-108", 9800.0, 160, "Transport recoltă și semințe"),
]
MACHINE_STATUS = {"axial": ("maintenance", "Revizie după campania de porumb")}
# operatorii obișnuiți ai fiecărui utilaj, în ordinea preferinței
DRIVERS = {"jd": ["op1"], "case": ["op4", "op1"], "fendt": ["op6", "op4"], "nh": ["op6", "op5"],
           "claas": ["op2"], "axial": ["op4", "op1"], "hardi": ["op3"], "man": ["op5"]}
# litri pe oră când utilajul e în echipajul de sprijin
SUPPORT_LPH = {"man": 9.0, "nh": 8.0}
# defecțiuni: utilajul nu lucrează în zilele astea (doar în programarea „reală”)
BREAKDOWNS = {"case": (date(2026, 4, 8), date(2026, 4, 15)), "claas": (date(2026, 7, 8), date(2026, 7, 10))}

# ─── Echipamente: cheie, nume, cod, tip, marcă, model, an, lățime, capacitate
IMPLEMENTS = [
    ("plug1", "PL-LEMKEN-DIAMANT16-01", "IMP-0001", "plow", "Lemken", "Diamant 16", 2019, 3.0, None),
    ("plug2", "PL-KVERNELAND-LB100-02", "IMP-0002", "plow", "Kverneland", "LB 100", 2017, 2.0, None),
    ("disc", "DH-KVERNELAND-QUALIDISC-01", "IMP-0003", "disc_harrow", "Kverneland", "Qualidisc Pro 6000", 2020, 6.0, None),
    ("comb", "CV-LEMKEN-KOMPAKTOR-01", "IMP-0004", "cultivator", "Lemken", "System-Kompaktor 6", 2018, 6.0, None),
    ("sem_c", "SE-HORSCH-PRONTO6DC-01", "IMP-0005", "seeder", "Horsch", "Pronto 6 DC", 2021, 6.0, None),
    ("sem_p", "SE-KINZE-3600-01", "IMP-0006", "seeder", "Kinze", "3600 (8 rânduri)", 2019, 5.6, None),
    ("spread", "FS-AMAZONE-ZATS-01", "IMP-0007", "fertilizer_spreader", "Amazone", "ZA-TS 4200", 2020, 24.0, 4200),
    ("rem1", "TR-KRAMPE-BIGBODY-01", "IMP-0008", "trailer", "Krampe", "Big Body 650", 2018, None, 18000),
    ("hdr_c", "HD-CLAAS-VARIO930-01", "IMP-0009", "header", "Claas", "Vario 930", 2018, 9.3, None),
    ("hdr_p", "HD-GERINGHOFF-ROTADISC-01", "IMP-0010", "header", "Geringhoff", "Rota Disc 8", 2016, 6.0, None),
    ("hdr_f", "HD-ZURN-SUNFLOWER-01", "IMP-0011", "header", "Zürn", "Sunflower 7.5", 2019, 7.5, None),
    ("cosit", "OT-KRONE-EASYCUT-01", "IMP-0012", "other", "Krone", "EasyCut R 320", 2017, 3.2, None),
    ("presa", "OT-KRONE-COMPRIMA-01", "IMP-0013", "other", "Krone", "Comprima V 180", 2017, None, None),
    ("grebla", "OT-KUHN-GA4321-01", "IMP-0014", "other", "Kuhn", "GA 4321", 2018, 4.2, None),
]

# ─── Resurse: cheie, nume, categorie, unitate, minim, stoc inițial, preț inițial
RESOURCES = [
    ("motorina", "Motorină", "fuel", "L", 3000, 6500, 23.10),
    ("npk", "NPK 16:16:16", "fertilizer", "kg", 2000, 1800, 11.40),
    ("azotat", "Azotat de amoniu 34,4%", "fertilizer", "kg", 2000, 0, 8.10),
    ("sem_grau", "Sămânță grâu Bezostaia (C1)", "seed", "kg", 0, 0, 7.20),
    ("sem_rapita", "Sămânță rapiță hibrid", "seed", "kg", 0, 0, 380.0),
    ("sem_porumb", "Sămânță porumb hibrid (sac 80.000 boabe)", "seed", "sac", 0, 0, 2150.0),
    ("sem_floarea", "Sămânță floarea-soarelui hibrid (sac 150.000 boabe)", "seed", "sac", 0, 0, 3300.0),
    ("erb_cereale", "Erbicid cereale păioase", "pesticide", "L", 20, 15, 410.0),
    ("erb_prasitoare", "Erbicid prășitoare", "pesticide", "L", 30, 0, 520.0),
    ("fungicid", "Fungicid sistemic", "pesticide", "L", 20, 10, 640.0),
    ("insecticid", "Insecticid", "pesticide", "L", 5, 4, 890.0),
    ("r_grau", "Recoltă Grâu", "harvest", "t", 0, 0, 3000.0),
    ("r_rapita", "Recoltă Rapiță", "harvest", "t", 0, 0, 7800.0),
    ("r_floarea", "Recoltă Floarea-soarelui", "harvest", "t", 0, 0, 6800.0),
    ("r_porumb", "Recoltă Porumb", "harvest", "t", 0, 0, 2800.0),
    ("r_lucerna", "Recoltă Lucernă", "harvest", "t", 0, 0, 2000.0),
    ("paie", "Paie baloți", "harvest", "t", 0, 0, 500.0),
]
RES = {r[0]: i + 1 for i, r in enumerate(RESOURCES)}
RES_ROW = {r[0]: r for r in RESOURCES}
HARVEST_RES = {"Grâu": "r_grau", "Rapiță": "r_rapita", "Floarea-soarelui": "r_floarea", "Porumb": "r_porumb", "Lucernă": "r_lucerna"}
SUPPLIERS = {"fuel": "Petrom Moldova SRL", "fertilizer": "Agrochim Nord SRL", "seed": "Semințe Elite SRL", "pesticide": "Syngenta Agro Moldova"}
BUYERS = {"r_grau": "Cereale Nord SA", "r_rapita": "Agro-Export Bălți SRL", "r_floarea": "Floarea Soarelui SA",
          "r_porumb": "Cereale Nord SA", "r_lucerna": "Ferma Zootehnică Cantemir", "paie": "Ferma Zootehnică Cantemir"}

# Prețul de achiziție în timp: factor față de prețul inițial, pe noduri lunare (interpolat).
PRICE_CURVES = {
    "fuel": [(date(2025, 8, 1), 1.00), (date(2025, 11, 1), 1.03), (date(2026, 2, 1), 1.06), (date(2026, 4, 15), 1.12),
             (date(2026, 7, 1), 1.08), (date(2026, 10, 1), 1.04), (date(2026, 12, 31), 1.02)],
    "fertilizer": [(date(2025, 8, 1), 1.00), (date(2026, 2, 1), 1.09), (date(2026, 4, 1), 1.13), (date(2026, 8, 1), 1.03), (date(2026, 12, 31), 1.05)],
    "seed": [(date(2025, 8, 1), 1.00), (date(2026, 3, 1), 1.06), (date(2026, 8, 1), 1.04), (date(2026, 12, 31), 1.05)],
    "pesticide": [(date(2025, 8, 1), 1.00), (date(2026, 12, 31), 1.06)],
}

# ─── Șabloane: cheie → (nume, tip, cultură, norme pe ha, grupă de lucru, opțiuni (utilaj, echipament, ha/oră),
#     motorină L/ha, sprijin (rol, opțiuni (utilaj, echipament)))
TEMPLATES = {
    "arat": ("Arat de toamnă", "plowing", None, {}, "soil", [("jd", "plug1", 1.5), ("case", "plug2", 1.05)], 24, None),
    "discuit": ("Discuit miriște", "disking", None, {}, "soil", [("jd", "disc", 4.2), ("case", "disc", 3.8)], 9, None),
    "pat": ("Pregătire pat germinativ", "seedbed_preparation", None, {}, "soil", [("case", "comb", 4.0), ("fendt", "comb", 4.2)], 8, None),
    "npk": ("Fertilizare de bază NPK", "fertilization", None, {"npk": 200}, "fert", [("fendt", "spread", 12), ("nh", "spread", 10)], 2.5, None),
    "azot": ("Fertilizare fazială cu azot", "fertilization", None, {"azotat": 150}, "fert", [("fendt", "spread", 12), ("nh", "spread", 10)], 2.5, None),
    "sem_grau": ("Semănat grâu", "seeding", "Grâu", {"sem_grau": 230}, "seed", [("fendt", "sem_c", 4.0), ("case", "sem_c", 3.8)], 6, ("supply", [("man", None), ("nh", "rem1")])),
    "sem_rapita": ("Semănat rapiță", "seeding", "Rapiță", {"sem_rapita": 3.5}, "seed", [("fendt", "sem_c", 4.2), ("case", "sem_c", 4.0)], 6, ("supply", [("man", None), ("nh", "rem1")])),
    "sem_porumb": ("Semănat porumb", "seeding", "Porumb", {"sem_porumb": 0.9}, "seed", [("fendt", "sem_p", 3.2), ("case", "sem_p", 3.0)], 6, ("supply", [("man", None), ("nh", "rem1")])),
    "sem_floarea": ("Semănat floarea-soarelui", "seeding", "Floarea-soarelui", {"sem_floarea": 0.45}, "seed", [("fendt", "sem_p", 3.3), ("case", "sem_p", 3.1)], 6, ("supply", [("man", None), ("nh", "rem1")])),
    "erb_cereale": ("Erbicidat cereale și rapiță", "herbicide_application", None, {"erb_cereale": 0.8}, "spray", [("hardi", None, 14)], 1.8, None),
    "erb_prasitoare": ("Erbicidat prășitoare", "herbicide_application", None, {"erb_prasitoare": 1.5}, "spray", [("hardi", None, 14)], 1.8, None),
    "fungicid": ("Tratament fungicid", "crop_treatment", None, {"fungicid": 0.9}, "spray", [("hardi", None, 14)], 1.8, None),
    "insecticid": ("Tratament insecticid rapiță", "crop_treatment", "Rapiță", {"insecticid": 0.2}, "spray", [("hardi", None, 15)], 1.8, None),
    "rec_grau": ("Recoltat grâu", "harvesting", "Grâu", {}, "harvest", [("claas", "hdr_c", 3.2)], 14, ("transport", [("man", None), ("nh", "rem1")])),
    "rec_rapita": ("Recoltat rapiță", "harvesting", "Rapiță", {}, "harvest", [("claas", "hdr_c", 3.0)], 13, ("transport", [("man", None), ("nh", "rem1")])),
    "rec_floarea": ("Recoltat floarea-soarelui", "harvesting", "Floarea-soarelui", {}, "harvest", [("claas", "hdr_f", 3.4), ("axial", "hdr_f", 3.0)], 13, ("transport", [("man", None), ("nh", "rem1")])),
    "rec_porumb": ("Recoltat porumb", "harvesting", "Porumb", {}, "harvest", [("axial", "hdr_p", 2.4), ("claas", "hdr_p", 2.6)], 18, ("transport", [("man", None), ("nh", "rem1")])),
    "cosit": ("Cosit lucernă", "mowing", "Lucernă", {}, "hay", [("nh", "cosit", 3.0)], 6, None),
    "balotat": ("Balotat lucernă", "baling", "Lucernă", {}, "hay", [("nh", "presa", 2.5)], 5, None),
    "paie": ("Balotat paie", "baling", None, {}, "hay", [("nh", "presa", 3.0)], 4, None),
    # T58: pașii unei coase de lucernă care nu au lucrări în istoricul fermei
    "greblat": ("Greblat lucernă", "raking", "Lucernă", {}, "hay", [("nh", "grebla", 4.0)], 3, None),
    "transport_baloti": ("Transport baloți", "bale_transport", None, {}, "hay", [("man", None, 5.0)], 2, None),
}

# ─── Pachete de lucrări (T58): nume, descriere, pași (șablon, ziua de început față de prima lucrare)
PACKAGES = [
    ("Lucernă, o coasă", "Cositul, greblatul, balotatul și transportul baloților la o coasă de lucernă.",
     [("cosit", 0), ("greblat", 1), ("balotat", 2), ("transport_baloti", 3)]),
]
TPL_ID = {k: i + 1 for i, k in enumerate(TEMPLATES)}

# ─── Terenurile: tarlale cu parcele-fâșii alăturate (nume, cod localitate, lat, lon, unghi, adâncime m, parcele)
BLOCKS = [
    ("Plopi - Valea Mare", "401", 46.1915, 28.1795, 12, 1200, 8),
    ("Plopi - La Cruce", "401", 46.2065, 28.2430, -20, 1100, 6),
    ("Gotesti - Dealul Viei", "501", 46.1160, 28.1560, 5, 1100, 7),
    ("Gotesti - Hârtop", "501", 46.1400, 28.2170, -8, 950, 5),
    ("Tartaul - Șesul Mare", "201", 46.1800, 28.4050, 25, 1200, 6),
    ("Lingura - La Iaz", "101", 46.2240, 28.3180, -15, 800, 4),
]

CROP_SHARES = [("Grâu", 140), ("Rapiță", 45), ("Floarea-soarelui", 85), ("Porumb", 95)]
YIELD = {"Grâu": (5.4, 0.55), "Rapiță": (3.1, 0.35), "Floarea-soarelui": (2.7, 0.3), "Porumb": (6.8, 0.8)}
EXPECTED = {"Grâu": 5.5, "Rapiță": 3.2, "Floarea-soarelui": 2.8, "Porumb": 7.0, "Lucernă": 6.5}
LUCERNE_CUTS = [(date(2026, 5, 12), 2.6), (date(2026, 6, 22), 2.2), (date(2026, 8, 3), 1.7)]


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
RAIN_PROB = {1: .22, 2: .22, 3: .26, 4: .30, 5: .32, 6: .30, 7: .22, 8: .18, 9: .22, 10: .27, 11: .30, 12: .28}


def build_weather():
    rng = random.Random(6601)
    days, anomaly, wet = {}, 0.0, False
    d = START - timedelta(days=1)
    while d <= TODAY + timedelta(days=30):
        doy = d.timetuple().tm_yday
        anomaly = 0.72 * anomaly + rng.gauss(0, 2.0)
        tmean = 10.5 + 13.0 * math.sin(2 * math.pi * (doy - 110) / 365) + anomaly
        amp = 4.5 + 2.5 * math.sin(2 * math.pi * (doy - 110) / 365) + rng.uniform(-1, 1)
        p = RAIN_PROB[d.month] + (0.18 if wet else 0)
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
    # grindina care a lovit floarea-soarelui și începutul lui decembrie, uscat, pentru arăturile târzii
    days[date(2026, 5, 18)] = Day(17.5, 5.0, 31.0, 96, 90, 34.0, 100)
    for n in range(1, 6):
        x = date(2026, 12, n)
        days[x] = Day(round(3.0 + n * 0.4, 1), 3.5, 0.0, 2 if n % 2 else 3, 78, 11.0, 50)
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


# ─── Geometrie ───────────────────────────────────────────────────────────────
@dataclass
class Field:
    id: str
    name: str
    cadastral: str
    area: float
    ring: list
    lat: float
    lon: float
    block: int


def shoelace(points):
    s = 0.0
    for (x1, y1), (x2, y2) in zip(points, points[1:] + points[:1]):
        s += x1 * y2 - x2 * y1
    return abs(s) / 2


def build_fields():
    rng = random.Random(6602)
    fields = []
    for b, (name, village, lat0, lon0, angle, depth, count) in enumerate(BLOCKS, start=1):
        widths = []
        for _ in range(count):
            area = rng.choice([rng.uniform(4.5, 10), rng.uniform(8, 14.5), rng.uniform(12, 22)])
            widths.append(area * 10000 / depth)
        xs, x = [0.0], 0.0
        for k, w in enumerate(widths):
            x += w + (6.0 if k % 3 == 2 else 0.0)  # un drum de exploatare la câteva parcele
            xs.append(x)
        far = [depth * (1 + rng.uniform(-0.06, 0.06)) for _ in xs]
        near = [rng.uniform(-12, 12) for _ in xs]
        rad, mlat, mlon = math.radians(angle), 110540.0, 111320.0 * math.cos(math.radians(lat0))
        for k in range(count):
            x0, x1 = xs[k], xs[k + 1] - (6.0 if k % 3 == 2 else 0.0)
            pts = [(x0, near[k]), (x1, near[k + 1])]
            if k == count - 1 and b % 2 == 0:  # colț tăiat de o perdea forestieră
                pts += [(x1, far[k + 1] * 0.82), (x1 - (x1 - x0) * 0.45, far[k + 1])]
            else:
                pts.append((x1, far[k + 1]))
            pts += [((x0 + x1) / 2, (far[k] + far[k + 1]) / 2 + rng.uniform(-9, 9)), (x0, far[k])]
            area_ha = round(shoelace(pts) / 10000, 2)
            ring = []
            for px, py in pts:
                rx, ry = px * math.cos(rad) - py * math.sin(rad), px * math.sin(rad) + py * math.cos(rad)
                ring.append([round(lon0 + rx / mlon, 6), round(lat0 + ry / mlat, 6)])
            ring.append(ring[0])
            fname = f"{name} {k + 1}"
            lat = sum(p[1] for p in ring[:-1]) / (len(ring) - 1)
            lon = sum(p[0] for p in ring[:-1]) / (len(ring) - 1)
            fields.append(Field(str(uuid.uuid5(NS, fname)), fname, f"2925{village}.{b:03d}.{k + 1:02d}", area_ha, ring, lat, lon, b))
    return fields


FIELDS = build_fields()

# ─── Asolamentul ─────────────────────────────────────────────────────────────


def assign_crops():
    """Cultura fiecărei parcele în 2025/26 și în 2026/27."""
    lucerne = [f for f in FIELDS if f.block == len(BLOCKS)]
    rest = [f for f in FIELDS if f.block != len(BLOCKS)]
    crops_25, idx, filled = {}, 0, 0.0
    for f in rest:
        crop, target = CROP_SHARES[min(idx, len(CROP_SHARES) - 1)]
        crops_25[f.id] = crop
        filled += f.area
        if filled >= target and idx < len(CROP_SHARES) - 1:
            idx, filled = idx + 1, 0.0
    for f in lucerne:
        crops_25[f.id] = "Lucernă"
    crops_26, rape_area = {}, 0.0
    for f in FIELDS:
        prev = crops_25[f.id]
        if prev == "Grâu":
            if rape_area < 45:
                crops_26[f.id] = "Rapiță"
                rape_area += f.area
            else:
                crops_26[f.id] = "Porumb"
        elif prev in ("Rapiță", "Floarea-soarelui"):
            crops_26[f.id] = "Grâu"
        elif prev == "Porumb":
            crops_26[f.id] = "Floarea-soarelui"
        else:
            crops_26[f.id] = "Lucernă"
    return crops_25, crops_26


CROPS_25, CROPS_26 = assign_crops()


# ─── Lucrări ─────────────────────────────────────────────────────────────────
@dataclass
class Crew:
    role: str
    machine: str
    implement: str | None
    operator: str


@dataclass
class Op:
    id: int
    field: Field
    fc: int
    tpl: str
    earliest: datetime
    area: float
    seq: int
    rate_factor: float = 1.0
    fuel_factor: float = 1.0
    use_factor: float = 1.0
    abandon: bool = False
    force_option: int | None = None
    crews: list = dc_field(default_factory=list)
    rate: float = 0.0
    planned: list = dc_field(default_factory=list)
    sessions: list = dc_field(default_factory=list)
    status: str = "planned"
    notes: str = ""
    completion_notes: str = ""
    review_session: int | None = None

    @property
    def t(self):
        return TEMPLATES[self.tpl]

    @property
    def hours(self):
        return self.area / self.rate


@dataclass
class FieldCrop:
    id: int
    field: Field
    season: int
    crop: str
    planted_at: date | None = None
    harvested_at: date | None = None
    production: float = 0.0
    recorded_at: datetime | None = None
    status: str = "open"
    closed_at: date | None = None
    notes: str = ""


OPS: list[Op] = []
FCS: list[FieldCrop] = []


def jitter_day(rng, d, spread=3):
    return d + timedelta(days=rng.randint(-spread, spread))


def add_op(rng, fc, tpl, d, area=None, **kw):
    op = Op(len(OPS) + 1, fc.field, fc.id, tpl, at(d, 7), area or fc.field.area, len(OPS),
            rate_factor=rng.uniform(0.9, 1.08), fuel_factor=rng.uniform(0.93, 1.07), **kw)
    OPS.append(op)
    return op


def plan_crops():
    rng = random.Random(6603)
    by_crop_25 = {}
    for f in FIELDS:
        fc = FieldCrop(len(FCS) + 1, f, 1, CROPS_25[f.id])
        FCS.append(fc)
        by_crop_25.setdefault(fc.crop, []).append(fc)
        c = fc.crop
        if c == "Grâu":
            add_op(rng, fc, "discuit", jitter_day(rng, date(2025, 9, 8)))
            add_op(rng, fc, "npk", jitter_day(rng, date(2025, 9, 24)))
            add_op(rng, fc, "pat", jitter_day(rng, date(2025, 9, 27)))
            add_op(rng, fc, "sem_grau", jitter_day(rng, date(2025, 10, 2)))
            add_op(rng, fc, "azot", jitter_day(rng, date(2026, 3, 6)))
            add_op(rng, fc, "erb_cereale", jitter_day(rng, date(2026, 4, 3)))
            if rng.random() < 0.55:
                add_op(rng, fc, "azot", jitter_day(rng, date(2026, 4, 16)))
            add_op(rng, fc, "fungicid", jitter_day(rng, date(2026, 5, 11)))
            add_op(rng, fc, "rec_grau", jitter_day(rng, date(2026, 7, 4), 2))
            if rng.random() < 0.65:
                add_op(rng, fc, "paie", jitter_day(rng, date(2026, 7, 14), 2))
        elif c == "Rapiță":
            add_op(rng, fc, "discuit", jitter_day(rng, date(2025, 8, 5)))
            add_op(rng, fc, "npk", jitter_day(rng, date(2025, 8, 16), 2))
            add_op(rng, fc, "pat", jitter_day(rng, date(2025, 8, 19), 2))
            add_op(rng, fc, "sem_rapita", jitter_day(rng, date(2025, 8, 24), 2))
            add_op(rng, fc, "erb_cereale", jitter_day(rng, date(2025, 9, 20)))
            add_op(rng, fc, "insecticid", jitter_day(rng, date(2025, 10, 8)))
            add_op(rng, fc, "azot", jitter_day(rng, date(2026, 3, 2)))
            add_op(rng, fc, "fungicid", jitter_day(rng, date(2026, 4, 22)))
            add_op(rng, fc, "rec_rapita", jitter_day(rng, date(2026, 6, 29), 2))
        elif c in ("Porumb", "Floarea-soarelui"):
            corn = c == "Porumb"
            add_op(rng, fc, "arat", jitter_day(rng, date(2025, 10, 20) if corn else date(2025, 10, 27), 4))
            add_op(rng, fc, "npk", jitter_day(rng, date(2026, 3, 20) if corn else date(2026, 3, 24)))
            add_op(rng, fc, "pat", jitter_day(rng, date(2026, 4, 12) if corn else date(2026, 4, 6)))
            add_op(rng, fc, "sem_porumb" if corn else "sem_floarea", jitter_day(rng, date(2026, 4, 21) if corn else date(2026, 4, 13)))
            add_op(rng, fc, "erb_prasitoare", jitter_day(rng, date(2026, 5, 16) if corn else date(2026, 5, 6)))
            if corn:
                add_op(rng, fc, "azot", jitter_day(rng, date(2026, 5, 26)))
                add_op(rng, fc, "rec_porumb", jitter_day(rng, date(2026, 10, 1), 4))
            else:
                add_op(rng, fc, "fungicid", jitter_day(rng, date(2026, 6, 15)))
                add_op(rng, fc, "rec_floarea", jitter_day(rng, date(2026, 9, 7), 3))
        else:  # lucerna semănată în 2024
            add_op(rng, fc, "npk", jitter_day(rng, date(2026, 3, 16)))
            for cut_day, _ in LUCERNE_CUTS:
                add_op(rng, fc, "cosit", jitter_day(rng, cut_day, 1))
                add_op(rng, fc, "balotat", cut_day + timedelta(days=3))

    # anomaliile sezonului 2025/26
    plough = max((o for o in OPS if o.tpl == "arat"), key=lambda o: o.area)
    plough.fuel_factor = 1.36
    plough.completion_notes = "Consum mare de motorină: teren tasat și umed, filtrul de aer înfundat."
    slow = sorted((o for o in OPS if o.tpl == "pat" and o.earliest.year == 2026), key=lambda o: -o.area)[1]
    slow.rate_factor = 0.62
    slow.completion_notes = "Mult mai lent decât estimarea: bulgări mari după iarna uscată, a trebuit trecut de două ori pe colțuri."
    over = [o for o in OPS if o.tpl == "azot" and CROPS_25[o.field.id] == "Grâu"][2]
    over.use_factor = 1.22
    over.completion_notes = "Distribuitorul a dat peste doză (reglaj greșit); corectat după verificare."
    abandon = [o for o in OPS if o.tpl == "fungicid" and CROPS_25[o.field.id] == "Floarea-soarelui"][0]
    abandon.abandon = True

    # 2026/27: lucrările de toamnă
    late = []
    for f in FIELDS:
        crop = CROPS_26[f.id]
        prev = CROPS_25[f.id]
        fc = FieldCrop(len(FCS) + 1, f, 2, crop)
        FCS.append(fc)
        if crop == "Rapiță":
            add_op(rng, fc, "discuit", jitter_day(rng, date(2026, 7, 22), 2))
            add_op(rng, fc, "npk", jitter_day(rng, date(2026, 8, 15), 2))
            add_op(rng, fc, "pat", jitter_day(rng, date(2026, 8, 18), 2))
            add_op(rng, fc, "sem_rapita", jitter_day(rng, date(2026, 8, 22), 2))
            add_op(rng, fc, "erb_cereale", jitter_day(rng, date(2026, 9, 16)))
            add_op(rng, fc, "insecticid", jitter_day(rng, date(2026, 10, 6)))
        elif crop == "Grâu":
            start = date(2026, 8, 3) if prev == "Rapiță" else date(2026, 9, 22)
            add_op(rng, fc, "discuit", jitter_day(rng, start))
            add_op(rng, fc, "npk", jitter_day(rng, date(2026, 9, 26)))
            add_op(rng, fc, "pat", jitter_day(rng, date(2026, 9, 29)))
            add_op(rng, fc, "sem_grau", jitter_day(rng, date(2026, 10, 5)))
            if rng.random() < 0.5:
                add_op(rng, fc, "erb_cereale", jitter_day(rng, date(2026, 11, 4)))
        elif crop == "Porumb":  # după grâu: discuit miriștea vara, arat toamna
            add_op(rng, fc, "discuit", jitter_day(rng, date(2026, 7, 27), 3))
            add_op(rng, fc, "arat", jitter_day(rng, date(2026, 10, 12), 4))
        elif crop == "Floarea-soarelui":  # după porumb: arat după recoltare
            late.append(add_op(rng, fc, "arat", jitter_day(rng, date(2026, 10, 28), 3)))
    # cea mai mare arătură după porumb începe pe 4 decembrie și e în lucru „azi”; două sunt planificate
    late.sort(key=lambda o: -o.area)
    late[0].earliest, late[0].force_option = at(date(2026, 12, 4), 7), 1
    late[0].notes = "Amânată din noiembrie: teren prea umed după ploi."
    for o in late[1:3]:
        o.earliest = at(date(2026, 12, 7), 7)


plan_crops()


# ─── Programarea pe utilaje, echipamente, operatori ──────────────────────────
class Schedule:
    def __init__(self, real):
        self.real = real
        self.cursor = {}
        self.last_field = {}

    def free_at(self, key):
        return self.cursor.get(key, datetime.combine(START, time(0)))

    def available(self, key, d):
        if not self.real or key not in BREAKDOWNS:
            return True
        a, b = BREAKDOWNS[key]
        return not (a <= d <= b)

    def place(self, op, crews, start):
        """Zilele de lucru ale lucrării, de la `start`, pe ferestrele zilnice."""
        kind = op.t[4]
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
            # sferturi de oră, cum le-ar nota un om
            stop = begin + timedelta(minutes=round(hours * 60 / 5) * 5)
            sessions.append([begin, stop])
            remaining -= hours
            if op.abandon and self.real:
                break
            d += timedelta(days=1)
            t = datetime.combine(d, window(d, kind)[0])
        return sessions

    def ready(self, keys, field_id, earliest):
        t = earliest
        for k in keys:
            free = self.free_at(k)
            if self.last_field.get(k) not in (None, field_id):
                free += timedelta(minutes=40)  # drumul până la alt teren
            t = max(t, free)
        return max(t, self.free_at("field:" + field_id))

    def commit(self, op, crews, sessions):
        end = sessions[-1][1]
        for c in crews:
            for k in (c.machine, c.implement, c.operator):
                if k:
                    self.cursor[k] = end
                    self.last_field[k] = op.field.id
        self.cursor["field:" + op.field.id] = end + timedelta(hours=12)


def plan_pass():
    sched = Schedule(real=False)
    for op in sorted(OPS, key=lambda o: (o.earliest, o.seq)):
        _, _, _, _, kind, options, _, support = op.t
        best = None
        choices = list(enumerate(options))
        if op.force_option is not None:
            choices = [choices[op.force_option]]
        for i, (machine, implement, rate) in choices:
            for operator in DRIVERS[machine]:
                keys = [machine, operator] + ([implement] if implement else [])
                start = sched.ready(keys, op.field.id, op.earliest)
                if best is None or start < best[0]:
                    best = (start, Crew("main", machine, implement, operator), rate)
        start, main, rate = best
        op.rate = rate * op.rate_factor
        crews = [main]
        if support:
            role, sup_options = support
            for machine, implement in sup_options:
                found = False
                for operator in DRIVERS[machine]:
                    if operator == main.operator or machine == main.machine:
                        continue
                    keys = [machine, operator] + ([implement] if implement else [])
                    if sched.ready(keys, op.field.id, op.earliest) <= start:
                        crews.append(Crew(role, machine, implement, operator))
                        found = True
                        break
                # porumbul și grâul au nevoie de două transporturi; restul, de unul
                if found and not (role == "transport" and op.area > 15 and op.tpl in ("rec_grau", "rec_porumb")):
                    break
        op.crews = crews
        op.planned = sched.place(op, crews, start)
        sched.commit(op, crews, op.planned)


def real_pass():
    sched = Schedule(real=True)
    for op in sorted(OPS, key=lambda o: (o.planned[0][0], o.seq)):
        keys = [k for c in op.crews for k in (c.machine, c.implement, c.operator) if k]
        start = sched.ready(keys, op.field.id, op.planned[0][0])
        sessions = sched.place(op, op.crews, start)
        sched.commit(op, op.crews, sessions)
        done = [s for s in sessions if s[0] < CUTOFF]
        if op.abandon:
            op.sessions, op.status = done, "canceled"
            op.notes = "Abandonată după prima zi: vânt puternic, apoi ploi; fereastra de tratament a trecut."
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
        if op.status != "planned" and delay >= 3 and not op.notes:
            reasons = []
            for c in op.crews:
                if c.machine in BREAKDOWNS:
                    a, b = BREAKDOWNS[c.machine]
                    if op.planned[0][0].date() <= b and sessions[0][0].date() >= a:
                        brand_model = {m[0]: f"{m[4]} {m[5]}" for m in MACHINES}[c.machine]
                        reasons.append(f"defecțiune la {brand_model}")
            op.notes = f"Începută cu {delay} zile întârziere" + (f" ({', '.join(reasons)})." if reasons else " din cauza vremii.")


plan_pass()
real_pass()


# ─── Recolte și culturi pe terenuri ──────────────────────────────────────────
def settle_crops():
    rng = random.Random(6604)
    by_fc = {}
    for op in OPS:
        by_fc.setdefault(op.fc, []).append(op)
    harvests = []  # (moment, field_crop, resursă, cantitate)
    for fc in FCS:
        ops = sorted(by_fc.get(fc.id, []), key=lambda o: o.sessions[0][0] if o.sessions else o.planned[0][0])
        sown = [o for o in ops if o.t[1] == "seeding" and o.status == "completed"]
        if sown:
            fc.planted_at = sown[-1].sessions[-1][1].date()
        if fc.season == 1 and fc.crop == "Lucernă":
            fc.planted_at = date(2024, 8, 28)
            fc.notes = "Lucernă semănată în august 2024, anul doi de producție."
            total = 0.0
            for op, (_, per_ha) in zip([o for o in ops if o.tpl == "balotat"], LUCERNE_CUTS):
                qty = round(fc.field.area * per_ha * rng.uniform(0.9, 1.1), 3)
                total = round(total + qty, 3)
                end = op.sessions[-1][1]
                harvests.append((end + timedelta(hours=1), fc, "r_lucerna", qty))
                fc.harvested_at, fc.recorded_at = end.date(), end + timedelta(hours=1)
            fc.production = total
            fc.status, fc.closed_at = "closed", date(2026, 10, 31)
        elif fc.season == 1:
            rec = [o for o in ops if o.t[1] == "harvesting"][0]
            mean, sd = YIELD[fc.crop]
            yld = rng.gauss(mean, sd)
            if fc.crop == "Floarea-soarelui" and any(o.abandon for o in ops):
                yld = 1.6
                fc.notes = "Grindina din 18 mai 2026 și tratamentul fungicid abandonat: producție mult sub așteptări."
            end = rec.sessions[-1][1]
            fc.production = round(fc.field.area * yld, 3)
            fc.harvested_at, fc.recorded_at = end.date(), end + timedelta(hours=1)
            fc.status, fc.closed_at = "closed", end.date() + timedelta(days=1)
            harvests.append((fc.recorded_at, fc, HARVEST_RES[fc.crop], fc.production))
            straw = [o for o in ops if o.tpl == "paie" and o.status == "completed"]
            if straw:
                s_end = straw[0].sessions[-1][1]
                harvests.append((s_end + timedelta(hours=1), fc, "paie", round(fc.field.area * rng.uniform(2.2, 2.9), 3)))
                fc.closed_at = max(fc.closed_at, s_end.date() + timedelta(days=1))
        else:
            if fc.crop == "Lucernă":
                fc.planted_at = date(2024, 8, 28)
                fc.notes = "Lucernă, anul trei de producție."
    return harvests


HARVESTS = settle_crops()


# ─── Alimentări ──────────────────────────────────────────────────────────────
def fuel_burn():
    """Litrii arși de fiecare utilaj, pe zi: (utilaj, zi) → [litri, primul început, operator]."""
    burn = {}
    for op in OPS:
        if not op.sessions:
            continue
        main_fuel = op.t[6] * op.area * op.fuel_factor / op.hours  # L/oră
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
    rng = random.Random(6605)
    moves = []
    for key, name, cat, unit, minimum, qty, price in RESOURCES:
        if qty:
            moves.append(Move(at(START - timedelta(days=1), 8), key, "inventory", qty, notes="Stoc inițial la preluarea fermei"))
    for op in OPS:
        if op.status != "completed":
            continue
        end = op.sessions[-1][1]
        for res, norm in op.t[3].items():
            qty = norm * op.area * op.use_factor
            qty = round(qty * 2) / 2 if RES_ROW[res][3] == "sac" else round(qty, 2)
            moves.append(Move(end, res, "consumption", -qty, op=op.id, notes="Consum la finalizarea operațiunii"))
    machine_names = {m[0]: m[1] for m in MACHINES}
    for (machine, d), (liters, first, operator) in sorted(BURN.items(), key=lambda kv: kv[1][1]):
        liters = max(10.0, round(liters * rng.uniform(0.97, 1.03)))
        when = first - timedelta(minutes=rng.choice([15, 20, 25, 30]))
        refuel = {"machine": machine, "liters": liters, "at": when, "meter": round(METERS[(machine, d)], 1), "by": operator}
        moves.append(Move(when, "motorina", "refuel", -liters, actor=operator, machine=machine,
                          notes="Alimentare " + machine_names[machine], refuel=refuel))
    for when, fc, res, qty in HARVESTS:
        crop = fc.crop if res != "paie" else "Paie"
        moves.append(Move(when, res, "harvest", qty, fc=fc.id,
                          notes=f"Recoltă {crop} - {fc.field.name} (Sezon 2025/2026)"))
    moves += sales(rng)
    moves += purchases(moves, rng)
    moves.sort(key=lambda m: (m.at, m.order, m.reason != "purchase"))
    return moves


SALE_PLAN = {
    # resursă → [(zile după recoltare sau dată fixă, parte din recoltă, preț lei/t)]
    "r_grau": [(1, 0.55, 3240), (date(2026, 11, 12), 0.25, 3560), (date(2026, 11, 26), 0.08, 3610)],
    "r_rapita": [(2, 0.6, 8450), (date(2026, 7, 21), 0.4, 8620)],
    "r_floarea": [(3, 0.6, 7380), (date(2026, 10, 22), 0.3, 7820)],
    "r_porumb": [(4, 0.5, 2960), (date(2026, 11, 18), 0.3, 3180)],
    "paie": [(date(2026, 8, 14), 0.5, 720), (date(2026, 9, 25), 0.3, 760)],
}


def sales(rng):
    out = []
    by_res = {}
    for when, fc, res, qty in HARVESTS:
        by_res.setdefault(res, []).append((when, qty))
    n = 0
    for res, plan in SALE_PLAN.items():
        lots = sorted(by_res.get(res, []))
        total = sum(q for _, q in lots)
        sold = 0.0
        for when_rule, share, price in plan:
            if isinstance(when_rule, int):
                # vândută din câmp: o parte din fiecare zi de recoltare
                for when, qty in lots:
                    day = (when + timedelta(days=when_rule)).date()
                    part = math.floor(qty * share * 1000) / 1000
                    sold += part
                    out.append((at(day, 11), res, part, price * rng.uniform(0.98, 1.02)))
            else:
                remaining = round(total - sold, 3)
                last = when_rule == plan[-1][0] and sum(x[1] for x in plan) >= 0.999
                part = remaining if last else min(math.floor(total * share * 1000) / 1000, remaining)
                sold += part
                out.append((at(when_rule, 11), res, part, price))
    # fânul de lucernă: câte o parte din fiecare coasă, în săptămânile de după
    for when, qty in sorted(by_res.get("r_lucerna", [])):
        for k, share in ((6, 0.35), (20, 0.35)):
            out.append((at((when + timedelta(days=k)).date(), 10), "r_lucerna", round(qty * share, 3), rng.choice([2350, 2400, 2480])))
    moves = []
    for when, res, qty, price in sorted(out):
        if qty <= 0:
            continue
        n += 1
        if when.weekday() == 6:
            when += timedelta(days=1)
        moves.append(Move(when, res, "sale", -qty, price=round(price, 2), party=BUYERS[res], doc=f"FV-{when.year}-{n:04d}",
                          notes="Vânzare recoltă"))
    return moves


def purchases(moves, rng):
    """Achiziții înaintea consumului: motorina în cisterne de 12–15 t, restul pe campanii."""
    out = []
    invoice = 0
    for key, name, cat, unit, minimum, qty0, price0 in RESOURCES:
        if cat == "harvest":
            continue
        flows = sorted((m.at, m.delta) for m in moves if m.res == key)
        stock = 0.0
        last_buy = at(START - timedelta(days=1), 9)
        for i, (when, delta) in enumerate(flows):
            if delta < 0 and stock + delta < (2500 if cat == "fuel" else 0):
                if cat == "fuel":
                    amount = rng.choice([12000, 13500, 15000])
                else:
                    horizon = when + timedelta(days=45)
                    need = -sum(dl for w, dl in flows[i:] if dl < 0 and w <= horizon) - stock
                    step = {"kg": 500, "sac": 5, "L": 10}[unit]
                    amount = math.ceil(need * 1.04 / step) * step
                lead = 3 if cat == "fuel" else 7
                buy = datetime.combine((when - timedelta(days=lead)).date(), time(9, 30))
                while buy.weekday() >= 5:
                    buy -= timedelta(days=1)
                buy = max(buy, last_buy + timedelta(hours=1))
                invoice += 1
                price = round(price_at(key, buy.date()) * rng.uniform(0.985, 1.015), 2)
                out.append(Move(buy, key, "purchase", amount, price=price, party=SUPPLIERS[cat],
                                doc=f"FF-{buy.year}-{invoice:04d}", notes="Recepție de la furnizor"))
                stock += amount
                last_buy = buy
            stock += delta
    # o tranșă de motorină în plus înainte de iarnă, la preț mai bun
    out.append(Move(at(date(2026, 11, 20), 9, 30), "motorina", "purchase", 8000, price=round(price_at("motorina", date(2026, 11, 20)) * 0.98, 2),
                    party=SUPPLIERS["fuel"], doc="FF-2026-9001", notes="Stoc pentru iarnă"))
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
def emit():
    out = []
    w = out.append
    w("-- Ferma simulată pe un sezon întreg (T66), generată de seeds/farm/generate.py; nu edita manual.")
    w("-- Se încarcă cu `make seed-farm` (bază separată, implicit agri_farm), după seeds/test_accounts.sql.")
    w(f"-- „Azi” pentru fermă: {TODAY.isoformat()}. Golește datele fermei din baza în care rulează.")
    w("BEGIN;")
    w("")
    w("""DO $$
DECLARE tables text;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM users WHERE email = 'operator1@agrierp.test') THEN
        RAISE EXCEPTION 'ferma.sql: lipsesc conturile de test; rulează întâi seeds/test_accounts.sql';
    END IF;
    SELECT string_agg(quote_ident(t), ', ') INTO tables
    FROM unnest(ARRAY['ai_analyses', 'user_notifications', 'notifications', 'machine_refuels', 'field_operation_sessions', 'field_operation_crews',
        'field_operations', 'field_crops', 'seasons', 'weather_snapshots', 'stock_movements', 'fields', 'implements', 'machines',
        'template_resources', 'template_machine_types', 'template_implement_types', 'template_crews', 'operation_package_steps', 'operation_packages', 'operation_templates']) AS t
    WHERE to_regclass('public.' || t) IS NOT NULL;
    EXECUTE 'TRUNCATE TABLE ' || tables || ' RESTART IDENTITY';
    UPDATE crops SET harvest_resource_id = NULL;
    DELETE FROM resources;
END $$;
""")
    # oamenii
    w("-- ─── Oamenii: operatorii 4–6 fără cont utilizabil, tarife pe oră și program (T77) ───")
    w("CREATE TEMP TABLE farm_people (key text PRIMARY KEY, user_id bigint) ON COMMIT DROP;")
    w("SELECT setval(pg_get_serial_sequence('users', 'id'), GREATEST((SELECT MAX(id) FROM users), 1));")
    for key, email, first, last, phone, rate, hours in PEOPLE:
        if first:
            w(f"INSERT INTO users (email, password_hash, role_id, email_confirmed) VALUES ({q(email)}, '!', (SELECT id FROM roles WHERE code = 'operator'), FALSE) ON CONFLICT (email) DO NOTHING;")
            w(f"INSERT INTO user_profiles (user_id, first_name, last_name, phone) SELECT id, {q(first)}, {q(last)}, {q(phone)} FROM users WHERE email = {q(email)} ON CONFLICT (user_id) DO UPDATE SET first_name = EXCLUDED.first_name, last_name = EXCLUDED.last_name, phone = EXCLUDED.phone;")
        w(f"UPDATE user_profiles SET hourly_rate = {rate}, work_hours_per_day = {hours} WHERE user_id = (SELECT id FROM users WHERE email = {q(email)});")
        w(f"INSERT INTO farm_people SELECT {q(key)}, id FROM users WHERE email = {q(email)};")
    w("INSERT INTO farm_people SELECT 'manager', id FROM users WHERE email = 'manager@agrierp.test';")
    w("CREATE OR REPLACE FUNCTION pg_temp.uid(p text) RETURNS bigint LANGUAGE sql STABLE AS $f$ SELECT user_id FROM farm_people WHERE key = p $f$;")
    w("")

    w("-- ─── Utilaje și echipamente ───")
    rows = []
    for i, (key, name, code, typ, brand, model, year, reg, meter0, rate, notes) in enumerate(MACHINES, start=1):
        status, extra = MACHINE_STATUS.get(key, ("active", None))
        rows.append(f"({i}, {q(name)}, {q(code)}, {q(typ)}, {q(brand)}, {q(model)}, {year}, {q(reg)}, 'diesel', {FINAL_METERS[key]}, {q(status)}, {q(extra or notes)}, {rate})")
    w("INSERT INTO machines (id, name, code, type, brand, model, year, registration_number, fuel_type, operating_hours, asset_status, notes, hourly_rate) VALUES\n    " + ",\n    ".join(rows) + ";")
    rows = []
    for i, (key, name, code, typ, brand, model, year, width, cap) in enumerate(IMPLEMENTS, start=1):
        rows.append(f"({i}, {q(name)}, {q(code)}, {q(typ)}, {q(brand)}, {q(model)}, {year}, {num(width, 1)}, {num(cap, 0) if cap else 'NULL'}, 'active')")
    w("INSERT INTO implements (id, name, code, type, brand, model, year, working_width, capacity, status) VALUES\n    " + ",\n    ".join(rows) + ";")
    w("")

    w("-- ─── Resurse (stocul și prețul mediu finale; istoricul e în mișcări) ───")
    rows = []
    for key, name, cat, unit, minimum, qty0, price0 in RESOURCES:
        qty, avg = FINAL_STOCK[key]
        rows.append(f"({RES[key]}, {q(name)}, {q(cat)}, {q(unit)}, {num(avg if avg is not None else price0)}, {num(qty)}, {minimum})")
    w("INSERT INTO resources (id, name, category, unit, price_per_unit, quantity, minimum_quantity) VALUES\n    " + ",\n    ".join(rows) + ";")
    w("""INSERT INTO crops (name, code, category, yield_unit, color) VALUES
    ('Grâu', 'wheat', 'cereale', 't', '#E3B505'), ('Porumb', 'corn', 'cereale', 't', '#F28C28'),
    ('Floarea-soarelui', 'sunflower', 'oleaginoase', 't', '#B8860B'), ('Rapiță', 'rapeseed', 'oleaginoase', 't', '#B5C934'),
    ('Lucernă', 'alfalfa', 'furaje', 't', '#3E8E7E')
ON CONFLICT (name) DO NOTHING;""")
    for crop, res in HARVEST_RES.items():
        w(f"UPDATE crops SET harvest_resource_id = {RES[res]} WHERE name = {q(crop)};")
    w("")

    w("-- ─── Șabloane: norme pe hectar (motorina doar ca normă: se scade din alimentări), tipuri de utilaje, echipaje ───")
    machine_type = {m[0]: m[3] for m in MACHINES}
    impl_type = {m[0]: m[3] for m in IMPLEMENTS}
    rows, res_rows, mt_rows, it_rows, crew_rows = [], [], [], [], []
    for key, (name, typ, crop, norms, kind, options, fuel, support) in TEMPLATES.items():
        tid = TPL_ID[key]
        crop_expr = f"(SELECT id FROM crops WHERE name = {q(crop)})" if crop else "NULL"
        rows.append(f"({tid}, {q(typ)}, {q(name)}, 'ha', {crop_expr})")
        res_rows.append(f"({tid}, {RES['motorina']}, {fuel}, 'Normă de motorină')")
        for res, norm in norms.items():
            res_rows.append(f"({tid}, {RES[res]}, {norm}, '')")
        for mt in sorted({machine_type[o[0]] for o in options}):
            mt_rows.append(f"({tid}, {q(mt)})")
        for it in sorted({impl_type[o[1]] for o in options if o[1]}):
            it_rows.append(f"({tid}, {q(it)})")
        if support:
            role, sup = support
            mts = "{" + ",".join(sorted({machine_type[m] for m, _ in sup})) + "}"
            its = "{" + ",".join(sorted({impl_type[i] for _, i in sup if i})) + "}"
            crew_rows.append(f"({tid}, {q(role)}, {q(mts)}, {q(its)}, 1, {2 if role == 'transport' else 1}, 0)")
    w("INSERT INTO operation_templates (id, operation_type, name, unit, crop_id) VALUES\n    " + ",\n    ".join(rows) + ";")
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

    w("-- ─── Terenuri: parcele-fâșii pe șase tarlale ───")
    rows = []
    for f in FIELDS:
        geom = '{"type":"Polygon","coordinates":[' + str(f.ring).replace(" ", "") + ']}'
        rows.append(f"({q(f.id)}, {q(f.name)}, {q(f.cadastral)}, {f.area}, {q(geom)})")
    w("INSERT INTO fields (id, name, cadastral_number, area_ha, geometry) VALUES\n    " + ",\n    ".join(rows) + ";")
    w("")

    w("-- ─── Sezoane și culturi pe terenuri ───")
    w("""INSERT INTO seasons (id, name, start_date, end_date, is_active, notes) VALUES
    (1, 'Sezon 2025/2026', '2025-08-01', '2026-11-15', FALSE, 'Sezon complet: primăvară ploioasă în aprilie, grindină pe 18 mai, vară caldă.'),
    (2, 'Sezon 2026/2027', '2026-07-15', NULL, TRUE, 'În curs: rapița și grâul semănate, arăturile pentru culturile de primăvară.');""")
    rows = []
    for fc in FCS:
        expected = EXPECTED.get(fc.crop)
        prod = num(fc.production, 3) if fc.production else "NULL"
        rows.append(f"({fc.id}, {q(fc.field.id)}, {fc.season}, (SELECT id FROM crops WHERE name = {q(fc.crop)}), {fc.field.area}, "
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
        rows.append(f"({op.id}, {q(op.field.id)}, {TPL_ID[op.tpl]}, {ts(p0)}, {ts(p1)}, {op.area}, {q(op.notes)}, {q(op.status)}, {op.fc}, "
                    f"{ts(s0)}, {ts(s1)}, {area_done}, {q(op.completion_notes)}, {progress}, {ts(p0 - timedelta(days=3))})")
        for pos, c in enumerate(op.crews):
            crew_rows.append(f"({op.id}, {q(c.role)}, {machine_id[c.machine]}, {impl_id[c.implement] if c.implement else 'NULL'}, pg_temp.uid({q(c.operator)}), {pos})")
        operator = op.crews[0].operator
        for s, e, pct, review in sess:
            sid += 1
            ended_by = "NULL" if review else f"pg_temp.uid({q(operator)})"
            sess_rows.append(f"({sid}, {op.id}, {ts(s)}, {ts(e)}, {pct}, {str(review).lower()}, {str(review).lower()}, pg_temp.uid({q(operator)}), {ended_by})")
    w("INSERT INTO field_operations (id, field_id, operation_template_id, planned_start_at, planned_end_at, area_planned_ha, notes, status,\n"
      "    field_crop_id, actual_start_at, actual_end_at, area_completed_ha, completion_notes, progress_percent, created_at) VALUES\n    " + ",\n    ".join(rows) + ";")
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
    w("INSERT INTO machine_refuels (id, machine_id, resource_id, liters, refueled_at, hour_meter, stock_movement_id, created_by, created_at) VALUES\n    " + ",\n    ".join(refuel_rows) + ";")
    w("")

    w("-- ─── Istoricul meteo: la 6 ore pe fiecare teren (simulat, aceleași zile ploioase ca în programare) ───")
    rows = []
    d = START
    while d <= TODAY:
        x = WEATHER[d]
        rows.append(f"({q(d.isoformat())}, {x.tmean}, {x.amp}, {x.rain}, {x.code}, {q(WEATHER_LABELS[x.code])}, {x.humidity}, {x.wind}, {x.cloud})")
        d += timedelta(days=1)
    w("CREATE TEMP TABLE farm_weather (day date, tmean float8, amp float8, rain float8, code int, label text, humidity int, wind float8, cloud int) ON COMMIT DROP;")
    w("INSERT INTO farm_weather VALUES\n    " + ",\n    ".join(rows) + ";")
    pts = ",\n    ".join(f"({q(f.id)}, {f.lat:.6f}, {f.lon:.6f})" for f in FIELDS)
    w(f"CREATE TEMP TABLE farm_points (field_id uuid, lat float8, lon float8) ON COMMIT DROP;\nINSERT INTO farm_points VALUES\n    {pts};")
    w(f"""INSERT INTO weather_snapshots (field_id, latitude, longitude, observed_at, temperature_c, condition, weather_code, humidity_percent,
    wind_speed_kmh, wind_direction_deg, precipitation_mm, cloud_cover_percent, source)
SELECT p.field_id, p.lat, p.lon, (w.day + make_interval(hours => h.hour)) AT TIME ZONE 'Europe/Chisinau',
       ROUND((w.tmean - w.amp * cos(2 * pi() * (h.hour - 4) / 24) + (p.lon - 28.25) * 3)::numeric, 1)::float8,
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
        RAISE EXCEPTION 'ferma.sql: stocul nu e suma mișcărilor';
    END IF;
    IF EXISTS (SELECT 1 FROM stock_movements WHERE resulting_quantity < 0) THEN
        RAISE EXCEPTION 'ferma.sql: o mișcare lasă stocul pe minus';
    END IF;
END $$;
DROP FUNCTION pg_temp.uid(text);
COMMIT;""")
    OUT.write_text("\n".join(out) + "\n", encoding="utf-8")


emit()

# ─── Rezumat ─────────────────────────────────────────────────────────────────
total_area = sum(f.area for f in FIELDS)
statuses = {}
for o in OPS:
    statuses[o.status] = statuses.get(o.status, 0) + 1
print(f"{OUT.name}: {len(FIELDS)} terenuri, {total_area:.1f} ha; {len(OPS)} lucrări {statuses}; "
      f"{sum(len(o.sessions) for o in OPS)} zile de lucru; {sum(1 for m in MOVES if m.refuel)} alimentări; {len(MOVES)} mișcări de stoc")
for crop in ("Grâu", "Rapiță", "Floarea-soarelui", "Porumb", "Lucernă"):
    a25 = sum(f.area for f in FIELDS if CROPS_25[f.id] == crop)
    a26 = sum(f.area for f in FIELDS if CROPS_26[f.id] == crop)
    print(f"  {crop}: {a25:.1f} ha în 2025/26, {a26:.1f} ha în 2026/27")
late = [o for o in OPS if o.notes.startswith("Începută")]  # noqa
print(f"  întârziate: {len(late)}; în lucru: {[ (o.field.name, o.tpl) for o in OPS if o.status == 'in_progress']}; "
      f"planificate: {[(o.field.name, o.tpl, o.planned[0][0].isoformat()) for o in OPS if o.status == 'planned']}")
