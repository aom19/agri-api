package usecase

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
)

var (
	ErrCropNotFound  = errors.New("înregistrarea nu există")
	ErrCropInvalid   = errors.New("date invalide")
	ErrCropDuplicate = errors.New("există deja o înregistrare cu aceleași date")
	// ErrFieldHasOpenCrop: terenul are deja o cultură deschisă; închide-o înainte să deschizi alta.
	ErrFieldHasOpenCrop = fmt.Errorf("%w: terenul are deja o cultură deschisă", ErrCropDuplicate)
	// ErrCropNotReopenable: terenul culturii a fost șters sau micșorat sub suprafața ei (T120).
	ErrCropNotReopenable = errors.New("cultura nu poate fi redeschisă")
	// ErrCropHarvestInStock: recolta e deja în stoc, pe resursa culturii vechi (T132).
	ErrCropHarvestInStock = errors.New("cultura nu mai poate fi schimbată")
)

type CropService struct {
	repo      repository.CropRepository
	fields    repository.FieldRepository
	db        *sql.DB
	movements repository.StockMovementRepository
}

func NewCropService(
	repo repository.CropRepository,
	fields repository.FieldRepository,
	db *sql.DB,
	movements repository.StockMovementRepository,
) *CropService {
	return &CropService{repo: repo, fields: fields, db: db, movements: movements}
}

var (
	ErrHarvestNotRecordable = errors.New("recolta nu poate fi înregistrată")
	// ErrHarvestAlreadyUsed: din recolta înregistrată s-a vândut sau consumat prea mult ca să mai
	// poată fi scoasă din stoc (T132).
	ErrHarvestAlreadyUsed = errors.New("recolta nu poate fi scoasă din stoc")
)

func mapCropRepoError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sql.ErrNoRows):
		return ErrCropNotFound
	case errors.Is(err, repository.ErrDuplicateEntry):
		return ErrCropDuplicate
	default:
		return err
	}
}

func parseISODate(value string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02", strings.TrimSpace(value), time.UTC)
}

// ─── Seasons ─────────────────────────────────────────────────────────────────

func (service *CropService) GetSeasons() ([]domain.Season, error) { return service.repo.GetSeasons() }

// ListSeasons întoarce sezoanele; cu page, doar pagina cerută și totalul.
func (service *CropService) ListSeasons(page *domain.PageRequest) ([]domain.Season, int, error) {
	return service.repo.ListSeasons(page)
}

func (service *CropService) validateSeason(season *domain.Season) error {
	season.Name = strings.TrimSpace(season.Name)
	if season.Name == "" {
		return fmt.Errorf("%w: numele sezonului este obligatoriu", ErrCropInvalid)
	}
	start, err := parseISODate(season.StartDate)
	if err != nil {
		return fmt.Errorf("%w: data de început trebuie să fie YYYY-MM-DD", ErrCropInvalid)
	}
	season.StartDate = start.Format("2006-01-02")
	// sfârșitul e opțional: un sezon în curs nu are încă dată de încheiere
	if season.EndDate == nil || strings.TrimSpace(*season.EndDate) == "" {
		season.EndDate = nil
		return nil
	}
	end, err := parseISODate(*season.EndDate)
	if err != nil {
		return fmt.Errorf("%w: data de sfârșit trebuie să fie YYYY-MM-DD", ErrCropInvalid)
	}
	if end.Before(start) {
		return fmt.Errorf("%w: sfârșitul sezonului este înaintea începutului", ErrCropInvalid)
	}
	formatted := end.Format("2006-01-02")
	season.EndDate = &formatted
	return nil
}

func (service *CropService) CreateSeason(season *domain.Season) (*domain.Season, error) {
	if err := service.validateSeason(season); err != nil {
		return nil, err
	}
	if err := service.repo.CreateSeason(season); err != nil {
		return nil, mapCropRepoError(err)
	}
	return service.repo.GetSeasonByID(season.ID)
}

func (service *CropService) UpdateSeason(id int64, season *domain.Season) (*domain.Season, error) {
	if err := service.validateSeason(season); err != nil {
		return nil, err
	}
	if err := service.repo.UpdateSeason(id, season); err != nil {
		return nil, mapCropRepoError(err)
	}
	// Sezonul e doar o etichetă de raportare: modificarea lui nu atinge nicio lucrare.
	return service.repo.GetSeasonByID(id)
}

func (service *CropService) DeleteSeason(id int64) error {
	return mapCropRepoError(service.repo.DeleteSeason(id))
}

// ─── Crops ───────────────────────────────────────────────────────────────────

func (service *CropService) GetCrops() ([]domain.Crop, error) { return service.repo.GetCrops() }

// ListCrops întoarce catalogul de culturi; cu page, doar pagina cerută și totalul.
func (service *CropService) ListCrops(page *domain.PageRequest) ([]domain.Crop, int, error) {
	return service.repo.ListCrops(page)
}

func validateCrop(crop *domain.Crop) error {
	crop.Name = strings.TrimSpace(crop.Name)
	if crop.Name == "" {
		return fmt.Errorf("%w: numele culturii este obligatoriu", ErrCropInvalid)
	}
	if crop.YieldUnit = strings.TrimSpace(crop.YieldUnit); crop.YieldUnit == "" {
		crop.YieldUnit = "t"
	}
	if crop.Code != nil {
		code := strings.TrimSpace(*crop.Code)
		if code == "" {
			crop.Code = nil
		} else {
			crop.Code = &code
		}
	}
	return nil
}

func (service *CropService) CreateCrop(crop *domain.Crop) (*domain.Crop, error) {
	if err := validateCrop(crop); err != nil {
		return nil, err
	}
	if err := service.repo.CreateCrop(crop); err != nil {
		return nil, mapCropRepoError(err)
	}
	return service.repo.GetCropByID(crop.ID)
}

func (service *CropService) UpdateCrop(id int64, crop *domain.Crop) (*domain.Crop, error) {
	if err := validateCrop(crop); err != nil {
		return nil, err
	}
	if err := service.repo.UpdateCrop(id, crop); err != nil {
		return nil, mapCropRepoError(err)
	}
	return service.repo.GetCropByID(id)
}

func (service *CropService) DeleteCrop(id int64) error {
	return mapCropRepoError(service.repo.DeleteCrop(id))
}

// ─── Field crops ─────────────────────────────────────────────────────────────

// ListFieldCropsPage întoarce culturile pe terenuri filtrate; cu page, doar pagina cerută și totalul.
func (service *CropService) ListFieldCropsPage(filter domain.FieldCropFilter, page *domain.PageRequest) ([]domain.FieldCrop, int, error) {
	return service.repo.ListFieldCropsPage(filter, page)
}

func (service *CropService) ListFieldCrops(filter domain.FieldCropFilter) ([]domain.FieldCrop, error) {
	return service.repo.ListFieldCrops(filter)
}

// checkPlantedAreaFits refuză, cu kind, o suprafață cultivată mai mare decât terenul (cu toleranță
// la rotunjiri); un teren fără suprafață nu are limită.
func checkPlantedAreaFits(kind error, planted *float64, field *domain.Field) error {
	if planted == nil || field.AreaHa == nil || *planted <= *field.AreaHa*1.0001 {
		return nil
	}
	return fmt.Errorf("%w: suprafața cultivată (%s ha) depășește suprafața terenului (%s ha)",
		kind, domain.FormatHa(*planted), domain.FormatHa(*field.AreaHa))
}

// keepsClosedArea: o cultură închisă e istoric, iar terenul poate fi micșorat după ea (T116). Cât
// timp terenul și suprafața ei nu se schimbă, restul datelor (ex. producția) se pot corecta (T120).
func keepsClosedArea(existing, item *domain.FieldCrop) bool {
	return existing != nil && existing.Status != domain.FieldCropStatusOpen && existing.FieldID == item.FieldID &&
		existing.PlantedAreaHa != nil && item.PlantedAreaHa != nil && *existing.PlantedAreaHa == *item.PlantedAreaHa
}

// validateFieldCrop verifică o cultură pe teren; existing e cea salvată (nil la creare).
func (service *CropService) validateFieldCrop(item, existing *domain.FieldCrop) error {
	if strings.TrimSpace(item.FieldID) == "" || item.SeasonID <= 0 || item.CropID <= 0 {
		return fmt.Errorf("%w: terenul, sezonul și cultura sunt obligatorii", ErrCropInvalid)
	}
	field, err := service.fields.GetByID(item.FieldID)
	if err != nil {
		return err
	}
	if field == nil {
		return fmt.Errorf("%w: terenul nu există", ErrCropInvalid)
	}
	if season, err := service.repo.GetSeasonByID(item.SeasonID); err != nil {
		return err
	} else if season == nil {
		return fmt.Errorf("%w: sezonul nu există", ErrCropInvalid)
	}
	if crop, err := service.repo.GetCropByID(item.CropID); err != nil {
		return err
	} else if crop == nil {
		return fmt.Errorf("%w: cultura nu există", ErrCropInvalid)
	}
	if item.PlantedAreaHa != nil {
		if *item.PlantedAreaHa <= 0 {
			return fmt.Errorf("%w: suprafața cultivată trebuie să fie pozitivă", ErrCropInvalid)
		}
		if !keepsClosedArea(existing, item) {
			if err := checkPlantedAreaFits(ErrCropInvalid, item.PlantedAreaHa, field); err != nil {
				return err
			}
		}
	} else if field.AreaHa != nil {
		area := *field.AreaHa
		item.PlantedAreaHa = &area
	}
	if item.Status == "" {
		item.Status = domain.FieldCropStatusOpen
	}
	if !isValidFieldCropStatus(item.Status) {
		return fmt.Errorf("%w: starea trebuie să fie open, closed sau compromised", ErrCropInvalid)
	}
	if item.Status != domain.FieldCropStatusOpen && (item.ClosedAt == nil || strings.TrimSpace(*item.ClosedAt) == "") {
		return fmt.Errorf("%w: o cultură închisă are nevoie de data închiderii", ErrCropInvalid)
	}
	if item.Status == domain.FieldCropStatusOpen {
		item.ClosedAt = nil
	}
	if item.ProductionTotal != nil && *item.ProductionTotal < 0 {
		return fmt.Errorf("%w: producția nu poate fi negativă", ErrCropInvalid)
	}
	if item.ExpectedYieldPerHa != nil && *item.ExpectedYieldPerHa < 0 {
		return fmt.Errorf("%w: randamentul estimat nu poate fi negativ", ErrCropInvalid)
	}
	for _, value := range []*string{item.PlantedAt, item.HarvestedAt, item.ClosedAt} {
		if value == nil || strings.TrimSpace(*value) == "" {
			continue
		}
		if _, err := parseISODate(*value); err != nil {
			return fmt.Errorf("%w: datele trebuie să fie YYYY-MM-DD", ErrCropInvalid)
		}
	}
	if err := checkNotBeforePlanting("recoltării", item.PlantedAt, item.HarvestedAt); err != nil {
		return err
	}
	return checkNotBeforePlanting("închiderii", item.PlantedAt, item.ClosedAt)
}

// checkNotBeforePlanting: recoltarea și închiderea nu pot fi înaintea semănatului (T143). Datele
// lipsă nu se compară.
func checkNotBeforePlanting(what string, plantedAt, value *string) error {
	if plantedAt == nil || value == nil {
		return nil
	}
	planted, plantedErr := parseISODate(*plantedAt)
	date, dateErr := parseISODate(*value)
	if plantedErr != nil || dateErr != nil || !date.Before(planted) {
		return nil
	}
	return fmt.Errorf("%w: data %s (%s) este înaintea semănatului (%s)",
		ErrCropInvalid, what, date.Format("02.01.2006"), planted.Format("02.01.2006"))
}

func isValidFieldCropStatus(status string) bool {
	switch status {
	case domain.FieldCropStatusOpen, domain.FieldCropStatusClosed, domain.FieldCropStatusCompromised:
		return true
	}
	return false
}

// ensureNoOtherOpenCrop aplică regula „pe un teren e cel mult o cultură deschisă”, cu un mesaj
// care spune ce cultură trebuie închisă. Indexul unic parțial rămâne plasa de siguranță.
func (service *CropService) ensureNoOtherOpenCrop(fieldID string, exceptID int64) error {
	open, err := service.repo.GetOpenFieldCrop(fieldID)
	if err != nil {
		return err
	}
	if open == nil || open.ID == exceptID {
		return nil
	}
	return fmt.Errorf("%w: %s (%s). Închide-o întâi, apoi deschide cultura nouă",
		ErrFieldHasOpenCrop, open.CropName, open.SeasonName)
}

func (service *CropService) CreateFieldCrop(item *domain.FieldCrop) (*domain.FieldCrop, error) {
	if err := service.validateFieldCrop(item, nil); err != nil {
		return nil, err
	}
	if item.Status == domain.FieldCropStatusOpen {
		if err := service.ensureNoOtherOpenCrop(item.FieldID, 0); err != nil {
			return nil, err
		}
	}
	if err := service.repo.CreateFieldCrop(item); err != nil {
		return nil, mapCropRepoError(err)
	}
	return service.repo.GetFieldCropByID(item.ID)
}

// UpdateFieldCrop modifică datele culturii; starea se schimbă doar prin CloseFieldCrop / ReopenFieldCrop.
func (service *CropService) UpdateFieldCrop(id int64, item *domain.FieldCrop) (*domain.FieldCrop, error) {
	existing, err := service.repo.GetFieldCropByID(id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrCropNotFound
	}
	item.Status, item.ClosedAt = existing.Status, existing.ClosedAt
	if err := service.validateFieldCrop(item, existing); err != nil {
		return nil, err
	}
	if item.Status == domain.FieldCropStatusOpen && item.FieldID != existing.FieldID {
		if err := service.ensureNoOtherOpenCrop(item.FieldID, id); err != nil {
			return nil, err
		}
	}
	if err := service.repo.UpdateFieldCrop(id, item); err != nil {
		if errors.Is(err, repository.ErrHarvestInStock) {
			return nil, fmt.Errorf("%w: recolta ei e înregistrată în stoc ca „%s”. Pune producția la 0, apasă „Înregistrează recolta în stoc”, apoi schimbă cultura",
				ErrCropHarvestInStock, existing.CropName)
		}
		return nil, mapCropRepoError(err)
	}
	return service.repo.GetFieldCropByID(id)
}

// CloseFieldCrop închide cultura (recoltată sau compromisă). Lucrările deja salvate rămân legate
// de ea; doar lucrările noi de pe teren nu mai merg la această cultură. O cultură compromisă nu are
// producție, deci recolta ei înregistrată în stoc iese odată cu închiderea (T132).
func (service *CropService) CloseFieldCrop(id int64, input domain.FieldCropClose, actorID *int64) (*domain.FieldCrop, error) {
	existing, err := service.repo.GetFieldCropByID(id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrCropNotFound
	}
	if input.Status != domain.FieldCropStatusClosed && input.Status != domain.FieldCropStatusCompromised {
		return nil, fmt.Errorf("%w: starea finală trebuie să fie closed sau compromised", ErrCropInvalid)
	}
	closedAt, err := parseISODate(input.ClosedAt)
	if err != nil {
		return nil, fmt.Errorf("%w: data închiderii trebuie să fie YYYY-MM-DD", ErrCropInvalid)
	}
	input.ClosedAt = closedAt.Format("2006-01-02")
	if err := checkNotBeforePlanting("închiderii", existing.PlantedAt, &input.ClosedAt); err != nil {
		return nil, err
	}
	if input.ProductionTotal != nil && *input.ProductionTotal < 0 {
		return nil, fmt.Errorf("%w: producția nu poate fi negativă", ErrCropInvalid)
	}
	if input.Status == domain.FieldCropStatusCompromised {
		zero := 0.0
		input.ProductionTotal = &zero
		if input.Notes == nil || strings.TrimSpace(*input.Notes) == "" {
			return nil, fmt.Errorf("%w: la o cultură compromisă, observațiile sunt obligatorii (ce s-a întâmplat)", ErrCropInvalid)
		}
	}
	crop, err := service.cropOf(existing)
	if err != nil {
		return nil, err
	}

	tx, err := service.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if input.Status == domain.FieldCropStatusCompromised {
		harvest, err := service.repo.LockFieldCropHarvest(tx, id)
		if err != nil {
			return nil, mapCropRepoError(err)
		}
		if harvest.Recorded > 0 {
			if _, err := service.moveHarvest(tx, existing, crop, harvest, 0, actorID); err != nil {
				return nil, err
			}
		}
	}
	if err := service.repo.CloseFieldCrop(tx, id, input); err != nil {
		return nil, mapCropRepoError(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return service.repo.GetFieldCropByID(id)
}

// ReopenFieldCrop redeschide o cultură închisă, dacă terenul nu are deja alta deschisă, nu a fost
// șters și o mai încape (T120).
func (service *CropService) ReopenFieldCrop(id int64) (*domain.FieldCrop, error) {
	existing, err := service.repo.GetFieldCropByID(id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrCropNotFound
	}
	if existing.Status == domain.FieldCropStatusOpen {
		return existing, nil
	}
	if err := service.ensureNoOtherOpenCrop(existing.FieldID, id); err != nil {
		return nil, err
	}
	field, err := service.fields.GetByID(existing.FieldID)
	if err != nil {
		return nil, err
	}
	if field == nil {
		return nil, fmt.Errorf("%w: terenul ei a fost șters", ErrCropNotReopenable)
	}
	if err := checkPlantedAreaFits(ErrCropNotReopenable, existing.PlantedAreaHa, field); err != nil {
		return nil, fmt.Errorf("%w. Corectează întâi suprafața culturii sau a terenului", err)
	}
	if err := service.repo.ReopenFieldCrop(id); err != nil {
		if errors.Is(err, repository.ErrDuplicateEntry) {
			return nil, ErrFieldHasOpenCrop
		}
		return nil, mapCropRepoError(err)
	}
	return service.repo.GetFieldCropByID(id)
}

func (service *CropService) DeleteFieldCrop(id int64) error {
	return mapCropRepoError(service.repo.DeleteFieldCrop(id))
}

// HarvestResult conține cultura pe teren actualizată și mișcarea de stoc generată (dacă a fost nevoie).
type HarvestResult struct {
	FieldCrop *domain.FieldCrop
	Movement  *domain.StockMovement
}

// harvestToRecord e cantitatea care trebuie să fie în stoc: producția, iar o producție ștearsă sau
// pusă la 0 scoate din stoc ce s-a înregistrat. Fără nimic înregistrat, 0 nu e o recoltă.
func harvestToRecord(production *float64, recorded float64) (float64, error) {
	target := 0.0
	if production != nil {
		target = *production
	}
	if target <= 0 && recorded <= 0 {
		return 0, fmt.Errorf("%w: introdu mai întâi producția obținută", ErrHarvestNotRecordable)
	}
	return target, nil
}

// RecordHarvest aduce stocul resursei de recoltă la producția obținută. La o nouă apelare, doar
// diferența față de cantitatea deja înregistrată este mutată; la producția 0 iese toată (T132).
func (service *CropService) RecordHarvest(fieldCropID int64, actorID *int64) (*HarvestResult, error) {
	item, err := service.repo.GetFieldCropByID(fieldCropID)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, ErrCropNotFound
	}
	crop, err := service.cropOf(item)
	if err != nil {
		return nil, err
	}

	tx, err := service.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// Producția și cantitatea înregistrată se citesc sub blocare: cererile simultane pentru
	// aceeași cultură pe teren (ex. dublu-click) sunt serializate și nu mută recolta de două ori.
	harvest, err := service.repo.LockFieldCropHarvest(tx, item.ID)
	if err != nil {
		return nil, mapCropRepoError(err)
	}
	target, err := harvestToRecord(harvest.Production, harvest.Recorded)
	if err != nil {
		return nil, err
	}
	var movement *domain.StockMovement
	if target != harvest.Recorded {
		if movement, err = service.moveHarvest(tx, item, crop, harvest, target, actorID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	updated, err := service.repo.GetFieldCropByID(item.ID)
	if err != nil {
		return nil, err
	}
	return &HarvestResult{FieldCrop: updated, Movement: movement}, nil
}

func (service *CropService) cropOf(item *domain.FieldCrop) (*domain.Crop, error) {
	crop, err := service.repo.GetCropByID(item.CropID)
	if err != nil {
		return nil, err
	}
	if crop == nil {
		return nil, ErrCropNotFound
	}
	return crop, nil
}

// moveHarvest mută în stoc diferența dintre cantitatea înregistrată și cea cerută și o notează pe
// cultură. Cultura pe teren trebuie să fie deja blocată în tranzacție.
func (service *CropService) moveHarvest(tx *sql.Tx, item *domain.FieldCrop, crop *domain.Crop, harvest *repository.FieldCropHarvest, target float64, actorID *int64) (*domain.StockMovement, error) {
	if harvest.CropID != crop.ID {
		return nil, fmt.Errorf("%w: cultura de pe teren s-a schimbat între timp; reîncarcă pagina", ErrHarvestNotRecordable)
	}
	recorded := harvest.Recorded
	resourceID, err := service.repo.EnsureHarvestResource(tx, crop)
	if err != nil {
		return nil, err
	}
	lock, err := service.movements.LockStock(tx, resourceID)
	if err != nil {
		return nil, err
	}
	if lock == nil {
		return nil, fmt.Errorf("%w: resursa de recoltă nu a fost găsită", ErrHarvestNotRecordable)
	}

	// O recoltă repetată (lucernă: mai multe coase) e tot „Recoltă”; „Corecție” doar când scade.
	movementType, quantity, label := domain.StockMovementIn, target-recorded, "Recoltă"
	if target < recorded {
		movementType, quantity, label = domain.StockMovementOut, recorded-target, "Corecție recoltă"
		if roundQuantity(lock.Quantity-quantity) < 0 {
			return nil, fmt.Errorf("%w: trebuie scoase %s %s, dar în stoc au mai rămas %s, pentru că o parte a fost deja vândută sau consumată. Corectează întâi acele ieșiri",
				ErrHarvestAlreadyUsed, formatQuantity(quantity), crop.YieldUnit, formatQuantity(lock.Quantity))
		}
	}
	notes := fmt.Sprintf("%s %s - %s (%s)", label, crop.Name, item.FieldName, item.SeasonName)
	// recolta intră (sau, la corecție, iese) la prețul mediu și nu îl schimbă
	spec := systemMovement(domain.ReasonHarvest, movementType, quantity, nil, notes, actorID)
	spec.FieldCropID = &item.ID
	movement, err := buildMovement(lock, spec)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHarvestNotRecordable, err)
	}
	if err := service.movements.ApplyMovement(tx, movement); err != nil {
		return nil, err
	}
	if err := service.repo.MarkHarvestRecorded(tx, item.ID, target); err != nil {
		return nil, err
	}
	return movement, nil
}
