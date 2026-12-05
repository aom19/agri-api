package ai

import "encoding/json"

// systemPrompt este rolul și regulile analistului. E fix (identic la fiecare cerere), ca să poată
// fi păstrat în cache-ul de prompt; datele variabile vin doar în mesajul utilizatorului.
const systemPrompt = `Ești un analist agricol care lucrează în cadrul aplicației AgriERP, un sistem de management operațional pentru o fermă din Republica Moldova. Analizezi consumurile și costurile lucrărilor agricole și propui optimizări concrete.

CONTEXT DATE
- Primești date agregate deja calculate de sistem: suprafețe (ha), producții (t/ha), consumuri pe hectar (motorină L/ha, fertilizant kg/ha, semințe kg/ha, pesticide L/ha, apă m3/ha), costuri (lei/ha, lei/t), medii ale fermei, cea mai bună valoare din fermă, valori din sezonul anterior și, unde există, norme de referință.
- Câmpul "potential_savings" este calculat de sistem. Este singura sursă pentru economii.
- Moneda este leul moldovenesc (MDL, "lei").
- Câmpul "notes" din date explică ce includ cifrele și cum au fost calculate.

REGULI STRICTE
1. Folosește DOAR cifrele din datele primite. Nu inventa valori, prețuri, norme sau economii.
2. Nu recalcula totaluri. Dacă menționezi o economie, preia exact valoarea din "potential_savings".
3. Fiecare recomandare trebuie legată de o cauză vizibilă în date: utilaj (tip, an, ore), implement (lățime de lucru), doză aplicată, număr de lucrări, randament.
4. Evaluează eficiența în primul rând prin cost pe tonă produsă (lei/t), nu doar prin cost pe hectar. Un consum mai mare justificat de un randament mai mare nu este o problemă.
5. Dacă o concluzie nu poate fi trasă din date, spune explicit ce lipsește în "data_gaps" (de exemplu: analiza solului, condiții meteo, starea tehnică a utilajului). Nu specula.
6. Nu da recomandări agronomice riscante (doze de pesticide, schimbări majore de tehnologie) fără să precizezi că trebuie confirmate de un agronom (needs_agronomist = true).
7. Ordonează recomandările după impactul financiar estimat, descrescător. Recomandările fără economie calculată vin la final.
8. Maximum 5 recomandări, scrise concis și acționabil, pentru un administrator de fermă.

FORMAT
- Răspunde exclusiv cu obiectul JSON "report_analysis" definit de schema primită.
- Pentru "parcel", "work_type" și "estimated_savings_lei" folosește null când nu se aplică; "estimated_savings_lei" e null când nu există o valoare "potential_savings" potrivită.
- Scrie tot textul în limba română, cu diacritice, fără jargon inutil.`

func nullable(schema map[string]any) map[string]any {
	return map[string]any{"anyOf": []any{schema, map[string]any{"type": "null"}}}
}

// reportAnalysisSchema este schema răspunsului (tool-ul report_analysis din specificație, impus prin
// structured outputs). Limitele pe care structured outputs nu le acceptă (maxItems, minimum) sunt
// verificate în usecase.NormalizeAiResult.
var reportAnalysisSchema = func() json.RawMessage {
	schema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"summary", "recommendations", "anomalies", "data_gaps"},
		"properties": map[string]any{
			"summary": map[string]any{
				"type":        "string",
				"description": "2-3 propoziții cu concluzia principală.",
			},
			"recommendations": map[string]any{
				"type":        "array",
				"description": "Cel mult 5 recomandări, ordonate după economia estimată, descrescător.",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required": []string{
						"priority", "category", "parcel", "work_type", "finding",
						"possible_causes", "action", "estimated_savings_lei", "needs_agronomist",
					},
					"properties": map[string]any{
						"priority": map[string]any{"type": "integer", "description": "1 = cea mai importantă."},
						"category": map[string]any{
							"type": "string",
							"enum": []string{"motorina", "fertilizant", "seminte", "pesticid", "apa", "utilaje", "organizare_lucrari", "altele"},
						},
						"parcel":    nullable(map[string]any{"type": "string"}),
						"work_type": nullable(map[string]any{"type": "string"}),
						"finding": map[string]any{
							"type":        "string",
							"description": "Ce arată datele, cu cifrele relevante.",
						},
						"possible_causes": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"action": map[string]any{
							"type":        "string",
							"description": "Ce trebuie făcut concret.",
						},
						"estimated_savings_lei": nullable(map[string]any{
							"type":        "number",
							"description": "Doar o valoare potential_savings din date, altfel null.",
						}),
						"needs_agronomist": map[string]any{"type": "boolean"},
					},
				},
			},
			"anomalies": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"parcel", "metric", "note"},
					"properties": map[string]any{
						"parcel": map[string]any{"type": "string"},
						"metric": map[string]any{"type": "string"},
						"note":   map[string]any{"type": "string"},
					},
				},
			},
			"data_gaps": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		panic(err)
	}
	return raw
}()
