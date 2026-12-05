package usecase_test

import (
	"errors"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"
)

func readyOperation() *dto.FieldOperationResponse {
	return &dto.FieldOperationResponse{
		ID: 1, Status: string(domain.FieldOperationStatusPlanned),
		MachineID: ptr(int64(1)), MachineStatus: ptr("active"),
		ImplementID: ptr(int64(1)), ImplementStatus: ptr("active"),
		OperatorID: ptr(int64(7)),
	}
}

func TestFieldOperationService_Validate(t *testing.T) {
	svc := usecase.NewFieldOperationService(&fieldOperationRepoMock{})
	start := time.Now()
	before := start.Add(-time.Hour)

	cases := map[string]struct {
		in  *domain.FieldOperation
		err error
	}{
		"teren lipsă":    {&domain.FieldOperation{OperationType: domain.OperationTypeSeeding}, usecase.ErrFieldOperationFieldRequired},
		"tip lipsă":      {&domain.FieldOperation{FieldID: "f"}, usecase.ErrFieldOperationTypeRequired},
		"status invalid": {&domain.FieldOperation{FieldID: "f", OperationType: domain.OperationTypeSeeding, Status: "x"}, usecase.ErrFieldOperationInvalidStatus},
		"date inversate": {&domain.FieldOperation{FieldID: "f", OperationType: domain.OperationTypeSeeding, PlannedStartAt: &start, PlannedEndAt: &before}, usecase.ErrFieldOperationBadDates},
	}
	for name, c := range cases {
		if _, err := svc.Create(c.in); !errors.Is(err, c.err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := svc.Create(nil); err == nil {
		t.Error("payload nil trebuie să dea eroare")
	}
	if _, err := svc.Create(&domain.FieldOperation{FieldID: "f", OperationType: domain.OperationTypeSeeding, AreaPlannedHa: ptr(-1.0)}); err == nil {
		t.Error("suprafața negativă trebuie să dea eroare")
	}
}

// T14: cu template, operațiunea moștenește tipul lui și nu reține unul propriu.
func TestFieldOperationService_OperationTypeFromTemplate(t *testing.T) {
	var saved *domain.FieldOperation
	repo := &fieldOperationRepoMock{
		getTemplateType: func(id int64) (domain.OperationType, error) {
			if id == 3 {
				return domain.OperationTypeSpraying, nil
			}
			return "", nil
		},
		create: func(op *domain.FieldOperation) error { saved = op; return nil },
		update: func(_ int64, op *domain.FieldOperation) error { saved = op; return nil },
		getByID: func(int64) (*dto.FieldOperationResponse, error) {
			return &dto.FieldOperationResponse{ID: 1, Status: "planned"}, nil
		},
	}
	svc := usecase.NewFieldOperationService(repo)

	for name, own := range map[string]domain.OperationType{"fără tip trimis": "", "același tip": domain.OperationTypeSpraying} {
		saved = nil
		if _, err := svc.Create(&domain.FieldOperation{FieldID: "f", OperationTemplateID: ptr(int64(3)), OperationType: own}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if saved.OperationType != "" {
			t.Errorf("%s: operațiunea cu template a reținut tipul %q", name, saved.OperationType)
		}
	}

	cases := map[string]struct {
		in  *domain.FieldOperation
		err error
	}{
		"tip diferit de template": {&domain.FieldOperation{FieldID: "f", OperationTemplateID: ptr(int64(3)), OperationType: domain.OperationTypeSeeding}, usecase.ErrFieldOperationTypeMismatch},
		"template inexistent":     {&domain.FieldOperation{FieldID: "f", OperationTemplateID: ptr(int64(9))}, usecase.ErrFieldOperationTemplateNotFound},
		"tip în afara enum-ului":  {&domain.FieldOperation{FieldID: "f", OperationType: "mulching"}, usecase.ErrFieldOperationTypeInvalid},
	}
	for name, c := range cases {
		if _, err := svc.Create(c.in); !errors.Is(err, c.err) {
			t.Errorf("create %s: %v", name, err)
		}
		if _, err := svc.Update(1, c.in); !errors.Is(err, c.err) {
			t.Errorf("update %s: %v", name, err)
		}
	}

	dbErr := errors.New("db down")
	repo.getTemplateType = func(int64) (domain.OperationType, error) { return "", dbErr }
	if _, err := svc.Create(&domain.FieldOperation{FieldID: "f", OperationTemplateID: ptr(int64(3))}); !errors.Is(err, dbErr) {
		t.Error("eroarea de citire a template-ului trebuie propagată")
	}
}

func TestFieldOperationService_CreateUpdateDelete(t *testing.T) {
	var saved *domain.FieldOperation
	repo := &fieldOperationRepoMock{
		create: func(op *domain.FieldOperation) error { op.ID = 5; saved = op; return nil },
		getByID: func(id int64) (*dto.FieldOperationResponse, error) {
			if id == 5 || id == 1 {
				return &dto.FieldOperationResponse{ID: id, Status: "planned"}, nil
			}
			return nil, nil
		},
	}
	svc := usecase.NewFieldOperationService(repo)

	created, err := svc.Create(&domain.FieldOperation{FieldID: "f", OperationType: domain.OperationTypeSeeding, Notes: "  note  "})
	if err != nil || created.ID != 5 {
		t.Fatalf("Create: %v, %+v", err, created)
	}
	if saved.Status != domain.FieldOperationStatusPlanned || saved.Notes != "note" {
		t.Errorf("statusul implicit / notele nu au fost normalizate: %+v", saved)
	}

	if _, err := svc.Update(9, &domain.FieldOperation{FieldID: "f", OperationType: domain.OperationTypeSeeding}); !errors.Is(err, usecase.ErrFieldOperationNotFound) {
		t.Errorf("update pe operațiune inexistentă: %v", err)
	}
	if _, err := svc.Update(1, &domain.FieldOperation{}); err == nil {
		t.Error("update cu payload invalid trebuie să dea eroare")
	}
	var updated *domain.FieldOperation
	repo.update = func(_ int64, op *domain.FieldOperation) error { updated = op; return nil }
	if _, err := svc.Update(1, &domain.FieldOperation{FieldID: "f", OperationType: domain.OperationTypeSeeding}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Status != domain.FieldOperationStatusPlanned {
		t.Error("statusul existent trebuie păstrat când lipsește din payload")
	}

	if _, err := svc.GetByID(9); !errors.Is(err, usecase.ErrFieldOperationNotFound) {
		t.Errorf("GetByID inexistent: %v", err)
	}
	if op, err := svc.GetByID(1); err != nil || op.ID != 1 {
		t.Errorf("GetByID: %v", err)
	}
	if _, err := svc.GetAll(repository.FieldOperationFilter{}); err != nil {
		t.Errorf("GetAll: %v", err)
	}
	if err := svc.Delete(9); !errors.Is(err, usecase.ErrFieldOperationNotFound) {
		t.Errorf("Delete inexistent: %v", err)
	}
	if err := svc.Delete(1); err != nil {
		t.Errorf("Delete: %v", err)
	}

	boom := errors.New("db down")
	repo.create = func(*domain.FieldOperation) error { return boom }
	if _, err := svc.Create(&domain.FieldOperation{FieldID: "f", OperationType: domain.OperationTypeSeeding}); !errors.Is(err, boom) {
		t.Error("eroarea de creare trebuie propagată")
	}
	repo.getByID = func(int64) (*dto.FieldOperationResponse, error) { return nil, boom }
	if _, err := svc.GetByID(1); !errors.Is(err, boom) {
		t.Error("eroarea de citire trebuie propagată")
	}
	if _, err := svc.Update(1, &domain.FieldOperation{FieldID: "f", OperationType: domain.OperationTypeSeeding}); !errors.Is(err, boom) {
		t.Error("eroarea de citire trebuie propagată la update")
	}
	if err := svc.Delete(1); !errors.Is(err, boom) {
		t.Error("eroarea de citire trebuie propagată la delete")
	}
}

func TestFieldOperationService_Start(t *testing.T) {
	current := readyOperation()
	started := false
	repo := &fieldOperationRepoMock{
		getByID: func(id int64) (*dto.FieldOperationResponse, error) {
			if id == 1 {
				return current, nil
			}
			return nil, nil
		},
		markStarted: func(int64, time.Time) error { started = true; return nil },
	}
	svc := usecase.NewFieldOperationService(repo)

	if _, err := svc.Start(9, nil); !errors.Is(err, usecase.ErrFieldOperationNotFound) {
		t.Errorf("start pe operațiune inexistentă: %v", err)
	}

	if _, err := svc.Start(1, nil); err != nil || !started {
		t.Fatalf("Start: %v (started=%v)", err, started)
	}

	// în lucru, cu ziua de lucru deschisă → nu se mai marchează pornirea
	started = false
	current.Status = string(domain.FieldOperationStatusInProgress)
	now := time.Now()
	current.OpenSessionStartedAt = &now
	if op, err := svc.Start(1, nil); err != nil || started || op != current {
		t.Errorf("start pe operațiune în lucru trebuie să fie idempotent: %v", err)
	}

	// T60: în lucru, oprită pentru azi → „Încep lucrul” deschide ziua următoare
	current.OpenSessionStartedAt = nil
	if _, err := svc.Start(1, nil); err != nil || !started {
		t.Errorf("reluarea a doua zi trebuie să deschidă o zi de lucru: %v (started=%v)", err, started)
	}
	current.OpenSessionStartedAt = &now

	current.Status = string(domain.FieldOperationStatusCompleted)
	if _, err := svc.Start(1, nil); !errors.Is(err, usecase.ErrFieldOperationCannotStart) {
		t.Errorf("start pe operațiune finalizată: %v", err)
	}

	// fără mașină și echipament, pornirea nu cere nimic în plus
	current = &dto.FieldOperationResponse{ID: 1, Status: string(domain.FieldOperationStatusPlanned)}
	if _, err := svc.Start(1, nil); err != nil {
		t.Errorf("start fără mașină și echipament: %v", err)
	}

	current = readyOperation()
	current.MachineStatus = ptr("maintenance")
	if _, err := svc.Start(1, nil); !errors.Is(err, usecase.ErrFieldOperationResourcesUnavailable) {
		t.Errorf("mașină indisponibilă: %v", err)
	}

	current = readyOperation()
	current.ImplementStatus = nil
	if _, err := svc.Start(1, nil); !errors.Is(err, usecase.ErrFieldOperationResourcesUnavailable) {
		t.Errorf("echipament fără status: %v", err)
	}

	current = readyOperation()
	boom := errors.New("db down")
	repo.markStarted = func(int64, time.Time) error { return boom }
	if _, err := svc.Start(1, nil); !errors.Is(err, boom) {
		t.Error("eroarea de pornire trebuie propagată")
	}
}

// Pornirea e refuzată cât timp operatorul, mașina sau echipamentul sunt pe altă lucrare în lucru;
// mesajul numește resursa și lucrarea care o ține ocupată.
func TestFieldOperationService_StartBlockedByBusyResources(t *testing.T) {
	current := readyOperation()
	current.OperatorID, current.OperatorName = ptr(int64(7)), ptr("Ion Pop")
	current.MachineName = ptr("JD 6R")
	var asked repository.FieldOperationConflictQuery
	busy := []dto.FieldOperationConflict{{
		OperationID: 12, FieldName: "Tarla Mare", OperationTypeName: "Pregătire sol",
		Status: "in_progress", Resources: []string{dto.ConflictResourceOperator, dto.ConflictResourceMachine},
		Shared: []dto.SharedResource{{Kind: dto.ConflictResourceOperator, Name: "Ion Pop"}, {Kind: dto.ConflictResourceMachine, Name: "JD 6R"}},
	}}
	started := false
	repo := &fieldOperationRepoMock{
		getByID: func(int64) (*dto.FieldOperationResponse, error) { return current, nil },
		inProgressConflicts: func(q repository.FieldOperationConflictQuery) ([]dto.FieldOperationConflict, error) {
			asked = q
			return busy, nil
		},
		markStarted: func(int64, time.Time) error { started = true; return nil },
	}
	svc := usecase.NewFieldOperationService(repo)

	_, err := svc.Start(1, nil)
	if !errors.Is(err, usecase.ErrFieldOperationResourceBusy) || started {
		t.Fatalf("pornirea cu resurse ocupate trebuie refuzată: %v (started=%v)", err, started)
	}
	want := "Operatorul Ion Pop și mașina JD 6R sunt deja pe lucrarea #12 (Pregătire sol - Tarla Mare), aflată în lucru. Finalizeaz-o întâi."
	if err.Error() != want {
		t.Errorf("mesaj:\n got %q\nwant %q", err.Error(), want)
	}
	if asked.ExcludeID != 1 || len(asked.OperatorIDs) != 1 || asked.OperatorIDs[0] != 7 || len(asked.MachineIDs) != 1 {
		t.Errorf("căutarea trebuie să excludă lucrarea și să trimită resursele ei: %+v", asked)
	}

	// trecerea în lucru din formular are aceeași regulă
	input := &domain.FieldOperation{FieldID: "f", OperationType: domain.OperationTypeSoilPreparation, OperatorID: ptr(int64(7)), Status: domain.FieldOperationStatusInProgress}
	if _, err := svc.Update(1, input); !errors.Is(err, usecase.ErrFieldOperationResourceBusy) {
		t.Errorf("update în lucru cu resurse ocupate: %v", err)
	}
	if _, err := svc.Create(input); !errors.Is(err, usecase.ErrFieldOperationResourceBusy) {
		t.Errorf("creare direct în lucru cu resurse ocupate: %v", err)
	}
	// o lucrare doar planificată se salvează oricum (suprapunerea e doar avertisment)
	input.Status = domain.FieldOperationStatusPlanned
	if _, err := svc.Update(1, input); err != nil {
		t.Errorf("planificarea nu e blocată: %v", err)
	}

	// după ce lucrarea suprapusă se termină, pornirea merge
	busy = nil
	if _, err := svc.Start(1, nil); err != nil || !started {
		t.Errorf("pornire cu resurse libere: %v", err)
	}
}

func TestFieldOperationService_FindConflicts(t *testing.T) {
	called := false
	repo := &fieldOperationRepoMock{findConflicts: func(repository.FieldOperationConflictQuery) ([]dto.FieldOperationConflict, error) {
		called = true
		return []dto.FieldOperationConflict{{OperationID: 3}}, nil
	}}
	svc := usecase.NewFieldOperationService(repo)
	start := time.Date(2026, 10, 20, 7, 0, 0, 0, time.UTC)

	if got, err := svc.FindConflicts(repository.FieldOperationConflictQuery{OperatorIDs: []int64{1}}); err != nil || len(got) != 0 || called {
		t.Errorf("fără dată de început nu se caută: %v, %v", err, got)
	}
	if got, err := svc.FindConflicts(repository.FieldOperationConflictQuery{StartAt: start}); err != nil || len(got) != 0 || called {
		t.Errorf("fără resurse nu se caută: %v, %v", err, got)
	}
	before := start.Add(-time.Hour)
	if _, err := svc.FindConflicts(repository.FieldOperationConflictQuery{StartAt: start, EndAt: &before, MachineIDs: []int64{1}}); !errors.Is(err, usecase.ErrFieldOperationBadDates) {
		t.Errorf("sfârșit înainte de început: %v", err)
	}
	if got, err := svc.FindConflicts(repository.FieldOperationConflictQuery{StartAt: start, MachineIDs: []int64{1}}); err != nil || len(got) != 1 {
		t.Errorf("FindConflicts: %v, %v", err, got)
	}
}

func TestFieldOperationService_AssignedUser(t *testing.T) {
	current := readyOperation()
	repo := &fieldOperationRepoMock{
		getByIDForAssignedUser: func(id, userID int64) (*dto.FieldOperationResponse, error) {
			if id == 1 && userID == 7 {
				return current, nil
			}
			return nil, nil
		},
	}
	svc := usecase.NewFieldOperationService(repo)

	if _, err := svc.GetByIDForAssignedUser(1, 8); !errors.Is(err, usecase.ErrFieldOperationNotFound) {
		t.Errorf("alt utilizator nu trebuie să vadă operațiunea: %v", err)
	}
	if op, err := svc.GetByIDForAssignedUser(1, 7); err != nil || op.ID != 1 {
		t.Errorf("GetByIDForAssignedUser: %v", err)
	}

	if _, err := svc.StartForAssignedUser(1, 8); !errors.Is(err, usecase.ErrFieldOperationNotFound) {
		t.Errorf("start pentru alt utilizator: %v", err)
	}
	if _, err := svc.StartForAssignedUser(1, 7); err != nil {
		t.Errorf("StartForAssignedUser: %v", err)
	}
	current.Status = string(domain.FieldOperationStatusInProgress)
	if _, err := svc.StartForAssignedUser(1, 7); err != nil {
		t.Errorf("StartForAssignedUser idempotent: %v", err)
	}
	current.Status = string(domain.FieldOperationStatusCanceled)
	if _, err := svc.StartForAssignedUser(1, 7); !errors.Is(err, usecase.ErrFieldOperationCannotStart) {
		t.Errorf("start pe operațiune anulată: %v", err)
	}

	current = readyOperation()
	boom := errors.New("db down")
	repo.markStarted = func(int64, time.Time) error { return boom }
	if _, err := svc.StartForAssignedUser(1, 7); !errors.Is(err, boom) {
		t.Error("eroarea de pornire trebuie propagată")
	}
	repo.getByIDForAssignedUser = func(int64, int64) (*dto.FieldOperationResponse, error) { return nil, boom }
	if _, err := svc.GetByIDForAssignedUser(1, 7); !errors.Is(err, boom) {
		t.Error("eroarea de citire trebuie propagată")
	}
	if _, err := svc.StartForAssignedUser(1, 7); !errors.Is(err, boom) {
		t.Error("eroarea de citire trebuie propagată la start")
	}
}

// T11: mașina și echipamentul trebuie să fie de un tip acceptat de template, și la creare, și la editare.
func TestFieldOperationService_AssetCompatibility(t *testing.T) {
	compat := &domain.AssetCompatibility{
		TemplateMachineTypes:   []string{"tractor"},
		TemplateImplementTypes: []string{"plow", "seeder"},
		MachineType:            "tractor",
		ImplementType:          "plow",
	}
	var asked []any
	repo := &fieldOperationRepoMock{
		getAssetCompatibility: func(templateID int64, machineID, implementID *int64) (*domain.AssetCompatibility, error) {
			asked = []any{templateID, machineID, implementID}
			return compat, nil
		},
		getByID: func(int64) (*dto.FieldOperationResponse, error) {
			return &dto.FieldOperationResponse{ID: 1, Status: "planned"}, nil
		},
	}
	svc := usecase.NewFieldOperationService(repo)
	input := func() *domain.FieldOperation {
		return &domain.FieldOperation{
			FieldID: "f", OperationType: domain.OperationTypeSeeding,
			OperationTemplateID: ptr(int64(3)), MachineID: ptr(int64(4)), ImplementID: ptr(int64(5)),
		}
	}

	if _, err := svc.Create(input()); err != nil {
		t.Fatalf("mașină și echipament potrivite: %v", err)
	}
	if asked[0] != int64(3) || *asked[1].(*int64) != 4 || *asked[2].(*int64) != 5 {
		t.Errorf("verificarea a primit: %v", asked)
	}

	compat.MachineType = "combine"
	if _, err := svc.Create(input()); !errors.Is(err, usecase.ErrFieldOperationMachineIncompatible) {
		t.Errorf("mașină nepotrivită la creare: %v", err)
	}
	if _, err := svc.Update(1, input()); !errors.Is(err, usecase.ErrFieldOperationMachineIncompatible) {
		t.Errorf("mașină nepotrivită la editare: %v", err)
	}

	compat.MachineType = "tractor"
	compat.ImplementType = "header"
	if _, err := svc.Create(input()); !errors.Is(err, usecase.ErrFieldOperationImplementIncompatible) {
		t.Errorf("echipament nepotrivit: %v", err)
	}

	// template fără tipuri: orice mașină și echipament
	compat.TemplateMachineTypes, compat.TemplateImplementTypes = nil, nil
	compat.MachineType = "combine"
	if _, err := svc.Create(input()); err != nil {
		t.Errorf("template fără tipuri: %v", err)
	}

	// fără template sau fără mașină și echipament, regula nu se aplică
	compat.TemplateMachineTypes = []string{"tractor"}
	asked = nil
	noTemplate := input()
	noTemplate.OperationTemplateID = nil
	noAssets := input()
	noAssets.MachineID, noAssets.ImplementID = nil, nil
	for name, in := range map[string]*domain.FieldOperation{"fără template": noTemplate, "fără mașină și echipament": noAssets} {
		if _, err := svc.Create(in); err != nil || asked != nil {
			t.Errorf("%s: %v (verificare apelată: %v)", name, err, asked != nil)
		}
	}

	boom := errors.New("db down")
	repo.getAssetCompatibility = func(int64, *int64, *int64) (*domain.AssetCompatibility, error) { return nil, boom }
	if _, err := svc.Create(input()); !errors.Is(err, boom) {
		t.Error("eroarea de citire a compatibilității trebuie propagată")
	}
}
