package usecase

import (
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

type geoJSONPolygon struct {
	Type        string        `json:"type"`
	Coordinates [][][]float64 `json:"coordinates"`
}

// FieldService contine logica de business pentru terenuri.
type FieldService struct {
	fieldRepo repository.FieldRepository
}

func NewFieldService(fieldRepo repository.FieldRepository) *FieldService {
	return &FieldService{fieldRepo: fieldRepo}
}

func (s *FieldService) GetFields() ([]domain.Field, error) {
	return s.fieldRepo.GetAll()
}

// ListFields întoarce terenurile filtrate, totalul și suprafața lor totală.
func (s *FieldService) ListFields(filter domain.FieldFilter, page *domain.PageRequest) ([]domain.Field, int, float64, error) {
	return s.fieldRepo.List(filter, page)
}

func (s *FieldService) GetFieldByID(id string) (*domain.Field, error) {
	if id == "" {
		return nil, errors.New("field id is required")
	}
	return s.fieldRepo.GetByID(id)
}

func (s *FieldService) CreateField(field *domain.Field) (*domain.Field, error) {
	if err := validateFieldInput(field); err != nil {
		return nil, err
	}
	f := &domain.Field{
		Name:            field.Name,
		CadastralNumber: field.CadastralNumber,
		AreaHa:          field.AreaHa,
		Geometry:        field.Geometry,
	}
	if err := s.fieldRepo.Create(f); err != nil {
		return nil, cadastralTaken(err, f.CadastralNumber)
	}
	return f, nil
}

func (s *FieldService) UpdateField(id string, field *domain.Field) (*domain.Field, error) {
	if id == "" {
		return nil, errors.New("field id is required")
	}
	if err := validateFieldInput(field); err != nil {
		return nil, err
	}

	existing, err := s.fieldRepo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, errors.New("field not found")
	}

	existing.Name = field.Name
	existing.CadastralNumber = field.CadastralNumber
	existing.AreaHa = field.AreaHa
	existing.Geometry = field.Geometry

	if err := s.fieldRepo.Update(id, existing); err != nil {
		return nil, cadastralTaken(err, existing.CadastralNumber)
	}

	return s.fieldRepo.GetByID(id)
}

// FieldCadastralTakenError: numărul cadastral e deja al altui teren.
type FieldCadastralTakenError struct{ Number string }

func (e *FieldCadastralTakenError) Error() string {
	return fmt.Sprintf("Există deja un teren cu numărul cadastral %s.", e.Number)
}

// cadastralTaken traduce încălcarea unicității numărului cadastral într-o eroare clară.
func cadastralTaken(err error, number *string) error {
	if errors.Is(err, repository.ErrDuplicateEntry) && number != nil {
		return &FieldCadastralTakenError{Number: *number}
	}
	return err
}

// MaxFieldImport: câte terenuri se pot importa deodată (T75).
const MaxFieldImport = 500

// ErrFieldImportInvalid: cel puțin un teren din import nu e valid; nu s-a salvat nimic.
var ErrFieldImportInvalid = errors.New("field import invalid")

// FieldImportError e problema unui teren din import, după poziția lui în listă.
type FieldImportError struct {
	Index   int    `json:"index"`
	Message string `json:"message"`
}

// ImportFields creează terenurile dintr-un fișier GeoJSON/KML citit în interfață (T75): toate sau
// niciunul. Întâi se verifică fiecare teren (contur, suprafață) și numerele cadastrale dublate în
// fișier sau deja folosite; cu vreo problemă întoarce ErrFieldImportInvalid și lista problemelor.
func (s *FieldService) ImportFields(fields []domain.Field) ([]domain.Field, []FieldImportError, error) {
	if len(fields) == 0 {
		return nil, nil, errors.Join(ErrFieldImportInvalid, errors.New("fișierul nu are terenuri de importat"))
	}
	if len(fields) > MaxFieldImport {
		return nil, nil, errors.Join(ErrFieldImportInvalid, fmt.Errorf("se pot importa cel mult %d terenuri deodată", MaxFieldImport))
	}

	var problems []FieldImportError
	seen := map[string]int{}
	var cadastral []string
	for i := range fields {
		field := &fields[i]
		if field.CadastralNumber != nil {
			trimmed := strings.TrimSpace(*field.CadastralNumber)
			field.CadastralNumber = &trimmed
			if trimmed == "" {
				field.CadastralNumber = nil
			}
		}
		if err := validateFieldInput(field); err != nil {
			problems = append(problems, FieldImportError{Index: i, Message: err.Error()})
			continue
		}
		if field.CadastralNumber == nil {
			continue
		}
		number := *field.CadastralNumber
		if first, ok := seen[number]; ok {
			problems = append(problems, FieldImportError{Index: i, Message: fmt.Sprintf("numărul cadastral %s apare de două ori în fișier (rândul %d)", number, first+1)})
			continue
		}
		seen[number] = i
		cadastral = append(cadastral, number)
	}

	existing, err := s.fieldRepo.ExistingCadastralNumbers(cadastral)
	if err != nil {
		return nil, nil, err
	}
	for _, number := range existing {
		problems = append(problems, FieldImportError{Index: seen[number], Message: fmt.Sprintf("numărul cadastral %s aparține deja unui teren", number)})
	}
	if len(problems) > 0 {
		sort.Slice(problems, func(a, b int) bool { return problems[a].Index < problems[b].Index })
		return nil, problems, ErrFieldImportInvalid
	}

	created := make([]domain.Field, len(fields))
	for i := range fields {
		created[i] = domain.Field{Name: fields[i].Name, CadastralNumber: fields[i].CadastralNumber, AreaHa: fields[i].AreaHa, Geometry: fields[i].Geometry}
	}
	if err := s.fieldRepo.CreateMany(created); err != nil {
		return nil, nil, err
	}
	return created, nil, nil
}

func (s *FieldService) DeleteField(id string) error {
	if id == "" {
		return errors.New("field id is required")
	}
	return s.fieldRepo.Delete(id)
}

func validateFieldInput(field *domain.Field) error {
	if field == nil {
		return errors.New("lipsesc datele terenului")
	}
	field.Name = strings.TrimSpace(field.Name)
	if field.Name == "" {
		return errors.New("numele terenului este obligatoriu")
	}
	if field.AreaHa != nil && *field.AreaHa < 0 {
		return errors.New("suprafața nu poate fi negativă")
	}
	if field.CadastralNumber != nil && strings.TrimSpace(*field.CadastralNumber) == "" {
		return errors.New("numărul cadastral nu poate fi gol")
	}

	// T75: terenul poate fi fără contur (completat mai târziu), dar atunci are suprafață
	if raw := strings.TrimSpace(string(field.Geometry)); raw == "" || raw == "null" {
		field.Geometry = nil
		if field.AreaHa == nil || *field.AreaHa <= 0 {
			return errors.New("un teren fără contur pe hartă are nevoie de suprafață")
		}
		return nil
	}

	var geometry geoJSONPolygon
	if err := json.Unmarshal(field.Geometry, &geometry); err != nil {
		return errors.New("conturul nu este un poligon GeoJSON valid")
	}
	if geometry.Type != "Polygon" {
		return errors.New("conturul trebuie să fie un poligon (Polygon)")
	}
	if len(geometry.Coordinates) == 0 || len(geometry.Coordinates[0]) < 4 {
		return errors.New("conturul trebuie să aibă cel puțin 3 puncte")
	}

	ring := geometry.Coordinates[0]
	for _, point := range ring {
		if len(point) < 2 {
			return errors.New("fiecare punct al conturului are nevoie de [lng, lat]")
		}
		lng := point[0]
		lat := point[1]
		if lng < -180 || lng > 180 || lat < -90 || lat > 90 {
			return errors.New("coordonatele conturului nu sunt în grade (WGS84)")
		}
	}

	first := ring[0]
	last := ring[len(ring)-1]
	if !almostEqual(first[0], last[0]) || !almostEqual(first[1], last[1]) {
		return errors.New("conturul trebuie închis (primul punct egal cu ultimul)")
	}

	return nil
}

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}
