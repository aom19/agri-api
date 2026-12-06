package domain

import "time"

// Refuel este o alimentare a unui utilaj din stocul fermei (T59). Scade stocul imediat, printr-o
// mișcare cu motivul „refuel”, la prețul mediu din acel moment; o alimentare greșită se anulează.
type Refuel struct {
	ID           int64     `json:"id"`
	MachineID    int64     `json:"machine_id"`
	MachineName  string    `json:"machine_name"`
	MachineCode  string    `json:"machine_code"`
	ResourceID   int64     `json:"resource_id"`
	ResourceName string    `json:"resource_name"`
	Unit         string    `json:"unit"`
	Liters       float64   `json:"liters"`
	RefueledAt   time.Time `json:"refueled_at"`
	HourMeter    *float64  `json:"hour_meter,omitempty"`
	Notes        string    `json:"notes"`
	// UnitCost / TotalCost: prețul mediu cu care a ieșit combustibilul din stoc.
	UnitCost         *float64   `json:"unit_cost,omitempty"`
	TotalCost        *float64   `json:"total_cost,omitempty"`
	StockMovementID  int64      `json:"stock_movement_id"`
	CancelMovementID *int64     `json:"cancel_movement_id,omitempty"`
	CancelledAt      *time.Time `json:"cancelled_at,omitempty"`
	CancelledByName  *string    `json:"cancelled_by_name,omitempty"`
	CreatedBy        *int64     `json:"created_by,omitempty"`
	CreatedByName    *string    `json:"created_by_name,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	// T62: Provisional = ultima alimentare a utilajului, împărțită pe lucrări doar provizoriu;
	// Unallocated = utilajul n-a lucrat până la alimentarea următoare, litrii nu sunt pe nicio lucrare.
	Provisional bool `json:"provisional"`
	Unallocated bool `json:"unallocated"`
}

// RefuelInput este cererea de înregistrare; fără RefueledAt, alimentarea e „acum”.
type RefuelInput struct {
	MachineID  int64
	ResourceID int64
	Liters     float64
	RefueledAt *time.Time
	HourMeter  *float64
	Notes      string
	ActorID    *int64
}

// RefuelCorrection: momentul corect al alimentării și citirea de bord (nil = fără citire). Litrii
// și utilajul nu se corectează: o alimentare greșită se anulează și se trece din nou (T72).
type RefuelCorrection struct {
	RefueledAt time.Time
	HourMeter  *float64
	ActorID    *int64
}

// RefuelFilter: utilaj, resursă, interval [From, To) și dacă se includ alimentările anulate.
type RefuelFilter struct {
	MachineID        int64
	ResourceID       int64
	From             *time.Time
	To               *time.Time
	IncludeCancelled bool
}

// RefuelSummary adună alimentările neanulate care trec de filtru.
type RefuelSummary struct {
	Count     int     `json:"count"`
	Liters    float64 `json:"liters"`
	TotalCost float64 `json:"total_cost"`
	Machines  int     `json:"machines"`
}

// RefuelPage este o pagină de alimentări, cu totalurile tuturor celor filtrate.
type RefuelPage struct {
	Page[Refuel]
	Summary RefuelSummary `json:"summary"`
}
