package domain

import "time"

// ResourceCategory — categoria resursei agricole
type ResourceCategory string

const (
	ResourceCategoryFuel       ResourceCategory = "fuel"
	ResourceCategoryFertilizer ResourceCategory = "fertilizer"
	ResourceCategorySeed       ResourceCategory = "seed"
	ResourceCategoryPesticide  ResourceCategory = "pesticide"
	ResourceCategoryWater      ResourceCategory = "water"
	ResourceCategoryHarvest    ResourceCategory = "harvest"
	ResourceCategoryOther      ResourceCategory = "other"
)

var validResourceCategories = map[ResourceCategory]struct{}{
	ResourceCategoryFuel:       {},
	ResourceCategoryFertilizer: {},
	ResourceCategorySeed:       {},
	ResourceCategoryPesticide:  {},
	ResourceCategoryWater:      {},
	ResourceCategoryHarvest:    {},
	ResourceCategoryOther:      {},
}

func (c ResourceCategory) IsValid() bool {
	_, ok := validResourceCategories[c]
	return ok
}

// ResourceCategories sunt categoriile în ordinea de afișare (T49: lista fixă, fără „tipuri”).
var ResourceCategories = []ResourceCategory{
	ResourceCategoryFuel,
	ResourceCategoryFertilizer,
	ResourceCategoryPesticide,
	ResourceCategorySeed,
	ResourceCategoryWater,
	ResourceCategoryHarvest,
	ResourceCategoryOther,
}

var resourceCategoryLabels = map[ResourceCategory]string{
	ResourceCategoryFuel:       "Combustibil",
	ResourceCategoryFertilizer: "Fertilizant",
	ResourceCategoryPesticide:  "Pesticid",
	ResourceCategorySeed:       "Semințe",
	ResourceCategoryWater:      "Apă",
	ResourceCategoryHarvest:    "Recoltă",
	ResourceCategoryOther:      "Altele",
}

// Label e numele categoriei în interfață; pentru un cod necunoscut, codul.
func (c ResourceCategory) Label() string {
	if label, ok := resourceCategoryLabels[c]; ok {
		return label
	}
	return string(c)
}

// ResourceUnits sunt unitățile în care se ține stocul unei resurse; m3 se afișează m³.
var ResourceUnits = []string{"L", "kg", "t", "m3", "buc"}

// IsValidResourceUnit spune dacă unitatea e din lista fixă.
func IsValidResourceUnit(unit string) bool {
	for _, u := range ResourceUnits {
		if u == unit {
			return true
		}
	}
	return false
}

// ResourceFilter sunt criteriile de listare, aplicate în SQL: categoria resursei și un text
// căutat în nume, categorie și unitate. Folosit și de resurse, și de stocuri.
type ResourceFilter struct {
	Category string
	Query    string
}

// CategoryCount este numărul de rânduri dintr-o categorie de resurse.
type CategoryCount struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}

// CategoryCounts însoțește listele filtrate: totalul și repartiția pe categorii, pentru butoanele
// de filtrare din interfață.
type CategoryCounts struct {
	Total      int             `json:"total"`
	ByCategory []CategoryCount `json:"by_category"`
}

// Resource — resursa agricolă, cu stocul ei. Quantity se modifică doar prin mișcări de stoc,
// astfel încât suma mișcărilor unei resurse să fie egală cu stocul ei curent.
type Resource struct {
	ID       int64            `json:"id"`
	Name     string           `json:"name"`
	Category ResourceCategory `json:"category"`
	Unit     string           `json:"unit"`
	// PricePerUnit e prețul mediu ponderat, calculat din achiziții (T50); nu se editează.
	PricePerUnit    float64   `json:"price_per_unit"`
	Quantity        float64   `json:"quantity"`
	MinimumQuantity float64   `json:"minimum_quantity"`
	Notes           string    `json:"notes,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}
