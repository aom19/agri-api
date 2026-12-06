package domain

// CostBreakdown: costul complet pe componente (T77); suma lor e costul real.
type CostBreakdown struct {
	ConsumablesCost float64 `json:"consumables_cost"`
	FuelCost        float64 `json:"fuel_cost"`
	LabourCost      float64 `json:"labour_cost"`
	MachineCost     float64 `json:"machine_cost"`
}

func (c CostBreakdown) Total() float64 {
	return c.ConsumablesCost + c.FuelCost + c.LabourCost + c.MachineCost
}

func (c *CostBreakdown) Add(other CostBreakdown) {
	c.ConsumablesCost += other.ConsumablesCost
	c.FuelCost += other.FuelCost
	c.LabourCost += other.LabourCost
	c.MachineCost += other.MachineCost
}

// Revenue: venitul din vânzări și profitul = venit − cost real; nil când nu s-a vândut nimic.
type Revenue struct {
	Revenue *float64 `json:"revenue,omitempty"`
	Profit  *float64 `json:"profit,omitempty"`
}

// AddRevenue adună venitul și recalculează profitul față de costul real.
func (r *Revenue) AddRevenue(revenue, realCost float64) {
	total := revenue
	if r.Revenue != nil {
		total += *r.Revenue
	}
	profit := total - realCost
	r.Revenue, r.Profit = &total, &profit
}

// Tipurile rapoartelor pe culturi.
type ReportCropStat struct {
	CropID             int64    `json:"crop_id"`
	CropName           string   `json:"crop_name"`
	YieldUnit          string   `json:"yield_unit"`
	FieldsCount        int      `json:"fields_count"`
	PlantedAreaHa      float64  `json:"planted_area_ha"`
	ProductionTotal    float64  `json:"production_total"`
	YieldPerHa         *float64 `json:"yield_per_ha,omitempty"`
	ExpectedYieldPerHa *float64 `json:"expected_yield_per_ha,omitempty"`
	EstimatedCost      float64  `json:"estimated_cost"`
	RealCost           float64  `json:"real_cost"`
	CostPerHa          *float64 `json:"cost_per_ha,omitempty"`
	CostBreakdown
	Revenue
}

// ReportSecondaryProduct este un produs secundar al culturii (ex. paie), intrat în stoc manual
// și legat de cultura pe teren, pe o altă resursă decât cea de recoltă.
type ReportSecondaryProduct struct {
	ResourceID   int64   `json:"resource_id"`
	ResourceName string  `json:"resource_name"`
	Unit         string  `json:"unit"`
	Quantity     float64 `json:"quantity"`
	TotalValue   float64 `json:"total_value"`
}

type ReportFieldCropRow struct {
	FieldCrop
	OperationsCount   int                      `json:"operations_count"`
	EstimatedCost     float64                  `json:"estimated_cost"`
	RealCost          float64                  `json:"real_cost"`
	CostPerHa         *float64                 `json:"cost_per_ha,omitempty"`
	SecondaryProducts []ReportSecondaryProduct `json:"secondary_products"`
	CostBreakdown
	Revenue
	// HarvestResourceID: resursa de recoltă a culturii; vânzările ei dau venitul.
	HarvestResourceID *int64 `json:"-"`
	// revenueShare: partea terenului din vânzările resursei de recoltă în sezon.
	revenueShare float64
}

// SetRevenueShare calculează partea terenului din vânzări: după producția culturilor din sezon cu
// aceeași resursă de recoltă sau, până la recoltă, după suprafața semănată.
func (row *ReportFieldCropRow) SetRevenueShare(groupProduction, groupArea float64) {
	switch {
	case groupProduction > 0:
		if row.ProductionTotal != nil {
			row.revenueShare = *row.ProductionTotal / groupProduction
		}
	case groupArea > 0 && row.PlantedAreaHa != nil:
		row.revenueShare = *row.PlantedAreaHa / groupArea
	}
}

// RevenueShare: partea terenului din vânzările resursei de recoltă.
func (row ReportFieldCropRow) RevenueShare() float64 { return row.revenueShare }

type ReportCropsTotals struct {
	FieldsCount     int      `json:"fields_count"`
	PlantedAreaHa   float64  `json:"planted_area_ha"`
	ProductionTotal float64  `json:"production_total"`
	YieldPerHa      *float64 `json:"yield_per_ha,omitempty"`
	EstimatedCost   float64  `json:"estimated_cost"`
	RealCost        float64  `json:"real_cost"`
	CostBreakdown
	Revenue
}

type ReportCrops struct {
	Season  *Season              `json:"season,omitempty"`
	Seasons []Season             `json:"seasons"`
	Totals  ReportCropsTotals    `json:"totals"`
	ByCrop  []ReportCropStat     `json:"by_crop"`
	Items   []ReportFieldCropRow `json:"items"`
}
