package usecase

import (
	"errors"
	"sort"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
)

var (
	ErrMapSeasonNotFound = errors.New("sezonul nu există")
	ErrMapFieldNotFound  = errors.New("terenul nu există")
)

const (
	mapDateLayout = "2006-01-02"
	// Panoul lateral arată implicit ultimele 10 lucrări ale terenului, cel mult 50.
	mapFieldWorksDefaultLimit = 10
	mapFieldWorksMaxLimit     = 50
)

// MapStageColors sunt culorile lucrărilor pe harta lucrărilor: fiecare grupă are o nuanță
// (maro pentru sol, verde pentru semănat, turcoaz pentru stropiri...), iar lucrările ei variații
// apropiate ale acesteia. Codurile vechi (soil_preparation, spraying...) își păstrează culoarea.
var MapStageColors = map[domain.OperationType]string{
	// Pregătire sol: maro, pământ lucrat
	domain.OperationTypePlowing:            "#5D4037",
	domain.OperationTypeDisking:            "#A1887F",
	domain.OperationTypeSubsoiling:         "#3E2723",
	domain.OperationTypeSeedbedPreparation: "#BCAAA4",
	domain.OperationTypeResidueChopping:    "#6D4C41",
	domain.OperationTypeSoilPreparation:    "#8D6E63",
	// Semănat: verde deschis
	domain.OperationTypeSeeding: "#7CB342",
	// Fertilizare: mov
	domain.OperationTypeFertilization: "#AB47BC",
	// Protecția plantelor: turcoaz
	domain.OperationTypeHerbicideApplication: "#00838F",
	domain.OperationTypeCropTreatment:        "#4DD0E1",
	domain.OperationTypeSpraying:             "#26C6DA",
	// Întreținere: albastru
	domain.OperationTypeHoeing:     "#5C6BC0",
	domain.OperationTypeIrrigation: "#1E88E5",
	// Recoltare: auriu și portocaliu
	domain.OperationTypeHarvesting: "#FFB300",
	domain.OperationTypeMowing:     "#FDD835",
	domain.OperationTypeRaking:     "#F57F17",
	domain.OperationTypeBaling:     "#E65100",
	// Transport: gri-albăstrui
	domain.OperationTypeHarvestTransport: "#546E7A",
	domain.OperationTypeBaleTransport:    "#78909C",
	domain.OperationTypeSupplyTransport:  "#90A4AE",
}

// mapUnknownStageColor colorează un tip de operațiune necunoscut.
const mapUnknownStageColor = "#607D8B"

// mapFallbackCropColors colorează culturile fără culoare în catalog, după id.
var mapFallbackCropColors = []string{
	"#4E79A7", "#59A14F", "#9C755F", "#76B7B2", "#EDC948", "#B07AA1", "#FF9DA7", "#E15759",
}

// MapSeasonSource găsește sezonul hărții culturilor (implementat de repository-ul culturilor).
type MapSeasonSource interface {
	GetSeasonByID(id int64) (*domain.Season, error)
	GetActiveOrLatestSeason() (*domain.Season, error)
}

// MapService calculează datele hărții (/map): culoarea și vechimea culturii fiecărui teren și
// starea lucrărilor lui. Frontend-ul doar afișează ce primește.
type MapService struct {
	repo    repository.MapRepository
	seasons MapSeasonSource
	now     func() time.Time
}

func NewMapService(repo repository.MapRepository, seasons MapSeasonSource) *MapService {
	return &MapService{repo: repo, seasons: seasons, now: time.Now}
}

// WithClock fixează momentul „acum” (teste).
func (s *MapService) WithClock(now func() time.Time) *MapService {
	s.now = now
	return s
}

// ─── Zile ────────────────────────────────────────────────────────────────────

// daysBetween numără zilele calendaristice de la `from` la `to` (fără efectul orei sau al orei de vară).
func daysBetween(from, to time.Time) int {
	a := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	b := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
	return int(b.Sub(a).Hours() / 24)
}

// daysSince întoarce zilele trecute de la `date`; nil dacă data e în viitor.
func daysSince(date, now time.Time) *int {
	days := daysBetween(date.In(now.Location()), now)
	if days < 0 {
		return nil
	}
	return &days
}

// ─── Harta culturilor ────────────────────────────────────────────────────────

// CropColor este culoarea culturii din catalog sau, în lipsă, una fixă din paletă după id.
func CropColor(cropID int64, color *string) string {
	if color != nil && *color != "" {
		return *color
	}
	return mapFallbackCropColors[int(cropID)%len(mapFallbackCropColors)]
}

// seasonEnd este ziua de după sfârșitul unui sezon încheiat; nil pentru un sezon în curs.
func seasonEnd(season *domain.Season, loc *time.Location) *time.Time {
	if season == nil || season.EndDate == nil {
		return nil
	}
	end, err := time.ParseInLocation(mapDateLayout, (*season.EndDate)[:min(len(*season.EndDate), len(mapDateLayout))], loc)
	if err != nil {
		return nil
	}
	next := end.AddDate(0, 0, 1)
	return &next
}

// GetCrops colorează terenurile după cultura curentă din sezon (implicit cel activ sau cel mai recent).
func (s *MapService) GetCrops(seasonID int64) (*domain.MapCropsResponse, error) {
	var season *domain.Season
	var err error
	if seasonID > 0 {
		if season, err = s.seasons.GetSeasonByID(seasonID); err != nil {
			return nil, err
		}
		if season == nil {
			return nil, ErrMapSeasonNotFound
		}
	} else if season, err = s.seasons.GetActiveOrLatestSeason(); err != nil {
		return nil, err
	}

	fields, err := s.repo.ListFields()
	if err != nil {
		return nil, err
	}
	cropByField := map[string]domain.MapFieldCrop{}
	if season != nil {
		crops, err := s.repo.ListSeasonFieldCrops(season.ID)
		if err != nil {
			return nil, err
		}
		for _, crop := range crops {
			cropByField[crop.FieldID] = crop
		}
	}
	lastWorks, err := s.repo.ListLastWorks(seasonEnd(season, s.now().Location()))
	if err != nil {
		return nil, err
	}
	lastByField := map[string]domain.MapLastWork{}
	for _, work := range lastWorks {
		lastByField[work.FieldID] = work
	}

	now := s.now()
	response := &domain.MapCropsResponse{
		Type:     domain.GeoJSONFeatureCollection,
		Season:   season,
		Features: make([]domain.MapCropFeature, 0, len(fields)),
		Summary:  []domain.MapCropSummary{},
	}
	summaryByCrop := map[int64]*domain.MapCropSummary{}
	for _, field := range fields {
		props := domain.MapCropProperties{FieldID: field.ID, Name: field.Name, AreaHa: field.AreaHa}
		if crop, ok := cropByField[field.ID]; ok {
			color := CropColor(crop.CropID, crop.Color)
			cropID, cropName := crop.CropID, crop.CropName
			props.CropID, props.CropName, props.Color = &cropID, &cropName, &color
			if crop.PlantedAt != nil {
				seeded := crop.PlantedAt.Format(mapDateLayout)
				props.SeededAt = &seeded
				props.DaysSinceSeeding = daysSince(*crop.PlantedAt, now)
			}
			entry := summaryByCrop[crop.CropID]
			if entry == nil {
				entry = &domain.MapCropSummary{CropID: crop.CropID, CropName: crop.CropName, Color: color}
				summaryByCrop[crop.CropID] = entry
			}
			entry.FieldsCount++
			if field.AreaHa != nil {
				entry.TotalAreaHa += *field.AreaHa
			}
		} else {
			response.FieldsWithoutCrop++
			if field.AreaHa != nil {
				response.FieldsWithoutCropAreaHa += *field.AreaHa
			}
		}
		if work, ok := lastByField[field.ID]; ok {
			workType, label, date := work.Type, work.Type.Label(), work.Date
			props.LastWorkType, props.LastWorkLabel, props.LastWorkDate = &workType, &label, &date
		}
		response.Features = append(response.Features, domain.MapCropFeature{
			Type: domain.GeoJSONFeature, Geometry: field.Geometry, Properties: props,
		})
	}

	for _, entry := range summaryByCrop {
		response.Summary = append(response.Summary, *entry)
	}
	sort.Slice(response.Summary, func(i, j int) bool {
		a, b := response.Summary[i], response.Summary[j]
		if a.TotalAreaHa != b.TotalAreaHa {
			return a.TotalAreaHa > b.TotalAreaHa
		}
		return a.CropName < b.CropName
	})
	return response, nil
}

// orderStageSummary pune rândurile legendei în ordinea lucrărilor dintr-un sezon (pe grupe, ca
// domain.OperationTypes); un cod necunoscut vine la sfârșit.
func orderStageSummary(summary map[domain.OperationType]*domain.MapStageSummary) []domain.MapStageSummary {
	rows := make([]domain.MapStageSummary, 0, len(summary))
	for _, stage := range domain.OperationTypes {
		if entry, ok := summary[stage]; ok {
			rows = append(rows, *entry)
			delete(summary, stage)
		}
	}
	unknown := make([]domain.MapStageSummary, 0, len(summary))
	for _, entry := range summary {
		unknown = append(unknown, *entry)
	}
	sort.Slice(unknown, func(i, j int) bool { return unknown[i].Stage < unknown[j].Stage })
	return append(rows, unknown...)
}

// ─── Harta lucrărilor: etapa curentă ─────────────────────────────────────────

// StageColor este culoarea unui tip de operațiune pe hartă.
func StageColor(stage domain.OperationType) string {
	if color, ok := MapStageColors[stage]; ok {
		return color
	}
	return mapUnknownStageColor
}

// DeriveFieldStage completează etapa unui teren din lucrările lui: tipul lucrării în desfășurare
// (cea începută cel mai recent) sau, altfel, al ultimei finalizate; plus următoarea planificată.
// Lucrările anulate nu contează.
func DeriveFieldStage(props domain.MapWorkProperties, ops []domain.MapStageOperation, now time.Time) domain.MapWorkProperties {
	var inProgress, done, next *domain.MapStageOperation
	for i := range ops {
		op := &ops[i]
		switch op.Status {
		case domain.FieldOperationStatusInProgress:
			if inProgress == nil || op.Date.After(inProgress.Date) {
				inProgress = op
			}
		case domain.FieldOperationStatusCompleted:
			if done == nil || op.Date.After(done.Date) {
				done = op
			}
		case domain.FieldOperationStatusPlanned:
			if next == nil || op.Date.Before(next.Date) {
				next = op
			}
		}
	}

	props.StageStatus = domain.MapStageNone
	stage := inProgress
	if stage != nil {
		props.StageStatus = domain.MapStageInProgress
	} else if done != nil {
		stage = done
		props.StageStatus = domain.MapStageDone
	}
	if stage != nil {
		stageType, label, color, date := stage.Type, stage.Type.Label(), StageColor(stage.Type), stage.Date
		props.Stage, props.StageLabel, props.StageColor, props.StageDate = &stageType, &label, &color, &date
		props.DaysInStage = daysSince(date, now)
	}
	if next != nil {
		nextType, label, date := next.Type, next.Type.Label(), next.Date
		props.NextWorkType, props.NextWorkLabel, props.NextWorkDate = &nextType, &label, &date
	}
	return props
}

// GetWorks colorează terenurile după etapa în care se află acum (tipul operațiunii).
func (s *MapService) GetWorks() (*domain.MapWorksResponse, error) {
	fields, err := s.repo.ListFields()
	if err != nil {
		return nil, err
	}
	ops, err := s.repo.ListStageOperations()
	if err != nil {
		return nil, err
	}
	opsByField := map[string][]domain.MapStageOperation{}
	for _, op := range ops {
		opsByField[op.FieldID] = append(opsByField[op.FieldID], op)
	}

	now := s.now()
	response := &domain.MapWorksResponse{
		Type:     domain.GeoJSONFeatureCollection,
		Features: make([]domain.MapWorkFeature, 0, len(fields)),
		Summary:  []domain.MapStageSummary{},
	}
	// legenda: doar lucrările care sunt etapa unui teren de pe hartă; ordinea vine la final
	summary := map[domain.OperationType]*domain.MapStageSummary{}
	for _, field := range fields {
		props := DeriveFieldStage(
			domain.MapWorkProperties{FieldID: field.ID, Name: field.Name, AreaHa: field.AreaHa},
			opsByField[field.ID], now)
		if props.Stage == nil {
			response.FieldsWithoutWorks++
			if field.AreaHa != nil {
				response.FieldsWithoutWorksAreaHa += *field.AreaHa
			}
		} else {
			entry := summary[*props.Stage]
			if entry == nil {
				stage := *props.Stage
				group := stage.Group()
				entry = &domain.MapStageSummary{
					Stage: stage, Label: *props.StageLabel, Color: *props.StageColor,
					Group: group, GroupLabel: group.Label(),
				}
				summary[stage] = entry
			}
			entry.FieldsCount++
			if props.StageStatus == domain.MapStageInProgress {
				entry.InProgressCount++
			}
			if field.AreaHa != nil {
				entry.TotalAreaHa += *field.AreaHa
			}
		}
		response.Features = append(response.Features, domain.MapWorkFeature{
			Type: domain.GeoJSONFeature, Geometry: field.Geometry, Properties: props,
		})
	}

	response.Summary = orderStageSummary(summary)
	return response, nil
}

// GetFieldWorks întoarce ultimele lucrări ale unui teren (implicit 10), pentru panoul lateral.
func (s *MapService) GetFieldWorks(fieldID string, limit int) (*domain.MapFieldWorksResponse, error) {
	if limit <= 0 {
		limit = mapFieldWorksDefaultLimit
	}
	if limit > mapFieldWorksMaxLimit {
		limit = mapFieldWorksMaxLimit
	}
	field, err := s.repo.GetField(fieldID)
	if err != nil {
		return nil, err
	}
	if field == nil {
		return nil, ErrMapFieldNotFound
	}
	works, err := s.repo.ListFieldWorks(fieldID, limit)
	if err != nil {
		return nil, err
	}

	response := &domain.MapFieldWorksResponse{FieldID: field.ID, FieldName: field.Name, Works: works}
	for i := range response.Works {
		work := &response.Works[i]
		work.TotalCost = 0
		for _, res := range work.Resources {
			if res.Cost != nil {
				work.TotalCost += *res.Cost
			}
		}
		response.TotalCost += work.TotalCost
	}
	return response, nil
}
