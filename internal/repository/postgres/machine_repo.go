package postgres

import (
	"agri-api/internal/domain"
	"database/sql"
)

// MachineRepo implementează repository.MachineRepository folosind PostgreSQL
type MachineRepo struct {
	db *sql.DB
}

// NewMachineRepo creează o nouă instanță a repository-ului pentru mașini
func NewMachineRepo(db *sql.DB) *MachineRepo {
	return &MachineRepo{db: db}
}

// marca, modelul și observațiile pot fi NULL în bază (ex. mașini introduse direct)
const machineListSelect = "SELECT id, name, code, type, COALESCE(brand, ''), COALESCE(model, ''), year, registration_number, fuel_type, asset_status, operating_hours, COALESCE(notes, ''), hourly_rate::float8 FROM machines WHERE deleted_at IS NULL"

func scanMachine(rows *sql.Rows) (domain.Machine, error) {
	var m domain.Machine
	var year sql.NullInt64
	var registrationNumber sql.NullString
	var fuelType sql.NullString
	var operatingHours sql.NullFloat64
	if err := rows.Scan(&m.ID, &m.Name, &m.Code, &m.Type, &m.Brand, &m.Model, &year, &registrationNumber, &fuelType, &m.Status, &operatingHours, &m.Notes, &m.HourlyRate); err != nil {
		return m, err
	}
	if year.Valid {
		y := int(year.Int64)
		m.Year = &y
	}
	if registrationNumber.Valid {
		m.RegistrationNumber = registrationNumber.String
	}
	if fuelType.Valid {
		ft := domain.FuelType(fuelType.String)
		m.FuelType = &ft
	}
	if operatingHours.Valid {
		w := operatingHours.Float64
		m.OperatingHours = &w
	}
	return m, nil
}

// GetAll returnează toate mașinile din baza de date, ordonate după nume.
func (machineRepo *MachineRepo) GetAll() ([]domain.Machine, error) {
	machines, _, err := machineRepo.List(domain.ListFilter{}, nil)
	return machines, err
}

// List întoarce mașinile, filtrate după textul căutat (nume, cod, tip, marcă, model, număr de înmatriculare), ordonate după nume; cu page, doar pagina cerută și totalul.
func (machineRepo *MachineRepo) List(filter domain.ListFilter, page *domain.PageRequest) ([]domain.Machine, int, error) {
	var args []interface{}
	query := machineListSelect + textSearchClause(filter.Query, &args, "name", "code", "type", "brand", "model", "registration_number")
	return listPage(machineRepo.db, query, args, "name, id", page, scanMachine)
}

// GetByID returnează o mașină după ID; returnează nil, nil dacă nu există
func (machineRepo *MachineRepo) GetByID(id int64) (*domain.Machine, error) {
	var m domain.Machine
	var year sql.NullInt64
	var registrationNumber sql.NullString
	var fuelType sql.NullString
	var operatingHours sql.NullFloat64
	err := machineRepo.db.QueryRow("SELECT id, name, code, type, brand, model, year, registration_number, fuel_type, asset_status, operating_hours, notes, hourly_rate::float8 FROM machines WHERE id = $1 AND deleted_at IS NULL", id).Scan(&m.ID, &m.Name, &m.Code, &m.Type, &m.Brand, &m.Model, &year, &registrationNumber, &fuelType, &m.Status, &operatingHours, &m.Notes, &m.HourlyRate)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if year.Valid {
		y := int(year.Int64)
		m.Year = &y
	}
	if operatingHours.Valid {
		w := float64(operatingHours.Float64)
		m.OperatingHours = &w
	}
	if registrationNumber.Valid {
		m.RegistrationNumber = registrationNumber.String
	}
	if fuelType.Valid {
		ft := domain.FuelType(fuelType.String)
		m.FuelType = &ft
	}
	return &m, nil
}

// Create inserează o mașină nouă și populează câmpul ID cu valoarea generată de DB
func (machineRepo *MachineRepo) Create(machine *domain.Machine) error {
	var fuelType any
	if machine.FuelType != nil {
		fuelType = string(*machine.FuelType)
	}
	var registrationNumber any
	if machine.RegistrationNumber != "" {
		registrationNumber = machine.RegistrationNumber
	}
	var operatingHours any
	if machine.OperatingHours != nil {
		operatingHours = *machine.OperatingHours
	}

	return machineRepo.db.QueryRow(
		"INSERT INTO machines (name, code, type, brand, model, year, registration_number, fuel_type, asset_status, operating_hours, notes, hourly_rate) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING id",
		machine.Name, machine.Code, machine.Type, machine.Brand, machine.Model, machine.Year, registrationNumber, fuelType, machine.Status, operatingHours, machine.Notes, machine.HourlyRate,
	).Scan(&machine.ID)
}

// Update modifică datele unei mașini existente identificate prin ID
func (machineRepo *MachineRepo) Update(id int64, machine *domain.Machine) error {
	var fuelType any
	if machine.FuelType != nil {
		fuelType = string(*machine.FuelType)
	}
	var registrationNumber any
	if machine.RegistrationNumber != "" {
		registrationNumber = machine.RegistrationNumber
	}
	var operatingHours any
	if machine.OperatingHours != nil {
		operatingHours = *machine.OperatingHours
	}

	_, err := machineRepo.db.Exec("UPDATE machines SET name = $1, code = $2, type = $3, brand = $4, model = $5, year = $6, registration_number = $7, fuel_type = $8, asset_status = $9, operating_hours = $10, notes = $11, hourly_rate = $12, updated_at = NOW() WHERE id = $13 AND deleted_at IS NULL", machine.Name, machine.Code, machine.Type, machine.Brand, machine.Model, machine.Year, registrationNumber, fuelType, machine.Status, operatingHours, machine.Notes, machine.HourlyRate, id)
	return err
}

// Delete arhivează mașina, dar nu cât e în lucrări planificate sau în lucru (T99): lucrările ar
// rămâne cu un utilaj care nu mai poate porni.
func (machineRepo *MachineRepo) Delete(id int64) error {
	return archiveUnlessInUse(machineRepo.db,
		`SELECT 1 FROM machines WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
		`UPDATE machines SET deleted_at = NOW() WHERE id = $1 AND deleted_at IS NULL`,
		id, func(tx *sql.Tx) error {
			n, err := countActiveOperations(tx, "machine_id", id)
			if err != nil || n == 0 {
				return err
			}
			return inUseByOperations("Utilajul", "utilaj", n)
		})
}

func (machineRepo *MachineRepo) UpdateStatus(tx *sql.Tx, id int64, status domain.AssetStatus) error {
	query := `UPDATE machines SET asset_status = $1, updated_at = NOW() WHERE id = $2 AND deleted_at IS NULL`
	_, err := tx.Exec(query, status, id)
	return err
}

// DB returnează conexiunea la baza de date pentru inițierea tranzacțiilor
func (machineRepo *MachineRepo) DB() *sql.DB {
	return machineRepo.db
}
