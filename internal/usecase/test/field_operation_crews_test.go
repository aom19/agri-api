package usecase_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"
)

// harvestWithTransport: recoltare cu combina 4 (Ion, 7) și un tractor de transport 5 (Ana, 8).
func harvestWithTransport() *dto.FieldOperationResponse {
	op := readyOperation()
	op.MachineID, op.OperatorID = ptr(int64(4)), ptr(int64(7))
	op.SupportCrews = []dto.FieldOperationCrewResponse{{
		ID: 50, Role: string(domain.CrewRoleTransport),
		MachineID: ptr(int64(5)), MachineStatus: ptr("active"), OperatorID: ptr(int64(8)),
	}}
	return op
}

// Echipajele de sprijin: rol de transport sau aprovizionare, nu goale, fără aceeași resursă de
// două ori (nici față de echipajul principal).
func TestFieldOperationService_ValidatesCrews(t *testing.T) {
	svc := usecase.NewFieldOperationService(&fieldOperationRepoMock{})
	base := func(crews ...domain.FieldOperationCrew) *domain.FieldOperation {
		return &domain.FieldOperation{
			FieldID: "f", OperationType: domain.OperationTypeHarvesting,
			MachineID: ptr(int64(4)), OperatorID: ptr(int64(7)), SupportCrews: &crews,
		}
	}
	cases := map[string]struct {
		input *domain.FieldOperation
		want  error
	}{
		"rol principal în sprijin": {base(domain.FieldOperationCrew{Role: domain.CrewRoleMain, MachineID: ptr(int64(5))}), usecase.ErrFieldOperationCrewInvalid},
		"rol necunoscut":           {base(domain.FieldOperationCrew{Role: "pilot", MachineID: ptr(int64(5))}), usecase.ErrFieldOperationCrewInvalid},
		"echipaj gol":              {base(domain.FieldOperationCrew{Role: domain.CrewRoleTransport}), usecase.ErrFieldOperationCrewInvalid},
		"combina de două ori":      {base(domain.FieldOperationCrew{Role: domain.CrewRoleTransport, MachineID: ptr(int64(4))}), usecase.ErrFieldOperationCrewDuplicate},
		"Ion în două echipaje":     {base(domain.FieldOperationCrew{Role: domain.CrewRoleSupply, OperatorID: ptr(int64(7))}), usecase.ErrFieldOperationCrewDuplicate},
	}
	for name, tc := range cases {
		if _, err := svc.Create(tc.input); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, aștept %v", name, err, tc.want)
		}
	}
	tooMany := make([]domain.FieldOperationCrew, domain.MaxSupportCrews+1)
	for i := range tooMany {
		tooMany[i] = domain.FieldOperationCrew{Role: domain.CrewRoleTransport, MachineID: ptr(int64(100 + i))}
	}
	if _, err := svc.Create(base(tooMany...)); !errors.Is(err, usecase.ErrFieldOperationCrewInvalid) {
		t.Errorf("prea multe echipaje: %v", err)
	}

	var saved *domain.FieldOperation
	ok := &fieldOperationRepoMock{create: func(op *domain.FieldOperation) error { saved = op; return nil }}
	input := base(domain.FieldOperationCrew{Role: domain.CrewRoleTransport, MachineID: ptr(int64(5)), OperatorID: ptr(int64(8))})
	if _, err := usecase.NewFieldOperationService(ok).Create(input); err != nil || saved == nil || len(*saved.SupportCrews) != 1 {
		t.Errorf("recoltare cu transport: %v", err)
	}
}

// Editarea fără echipaje trimise le păstrează pe cele salvate: verificările (duplicat, resurse
// șterse, resurse ocupate) le iau în calcul.
func TestFieldOperationService_UpdateKeepsSavedCrews(t *testing.T) {
	current := harvestWithTransport()
	var archivedAsked repository.FieldOperationReferences
	var busyAsked repository.FieldOperationConflictQuery
	repo := &fieldOperationRepoMock{
		getByID: func(int64) (*dto.FieldOperationResponse, error) { return current, nil },
		archivedReferences: func(refs repository.FieldOperationReferences) ([]string, error) {
			archivedAsked = refs
			return nil, nil
		},
		inProgressConflicts: func(q repository.FieldOperationConflictQuery) ([]dto.FieldOperationConflict, error) {
			busyAsked = q
			return nil, nil
		},
	}
	svc := usecase.NewFieldOperationService(repo)

	// operatorul principal devine Ana, care e deja pe transport
	clash := &domain.FieldOperation{FieldID: "f", OperationType: domain.OperationTypeHarvesting, MachineID: ptr(int64(4)), OperatorID: ptr(int64(8))}
	if _, err := svc.Update(1, clash); !errors.Is(err, usecase.ErrFieldOperationCrewDuplicate) {
		t.Errorf("Ana în două echipaje: %v", err)
	}

	// un tractor nou pe transport: doar el se verifică la „șters”
	input := &domain.FieldOperation{
		FieldID: "f", OperationType: domain.OperationTypeHarvesting, MachineID: ptr(int64(4)), OperatorID: ptr(int64(7)),
		SupportCrews: &[]domain.FieldOperationCrew{
			{ID: 50, Role: domain.CrewRoleTransport, MachineID: ptr(int64(5)), OperatorID: ptr(int64(8))},
			{Role: domain.CrewRoleTransport, MachineID: ptr(int64(6))},
		},
	}
	if _, err := svc.Update(1, input); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(archivedAsked.MachineIDs) != 1 || archivedAsked.MachineIDs[0] != 6 || len(archivedAsked.OperatorIDs) != 0 {
		t.Errorf("doar ce s-a adăugat se verifică: %+v", archivedAsked)
	}
	// editarea unei lucrări planificate nu verifică resursele ocupate (T97: nu poate porni din formular)
	if len(busyAsked.MachineIDs) != 0 || len(busyAsked.OperatorIDs) != 0 {
		t.Errorf("editarea nu pornește lucrarea: %+v", busyAsked)
	}

	// la pornire se verifică resursele tuturor echipajelor salvate
	repo.markStarted = func(int64, time.Time) error { return nil }
	if _, err := svc.Start(1, nil); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if len(busyAsked.MachineIDs) != 2 || len(busyAsked.OperatorIDs) != 2 {
		t.Errorf("toate resursele echipajelor sunt verificate la pornire: %+v", busyAsked)
	}
}

// Operatorul de transport vede lucrarea, dar n-o pornește și n-o finalizează; utilajele de
// sprijin trebuie să fie active la pornire.
func TestFieldOperationService_SupportOperatorCannotStart(t *testing.T) {
	current := harvestWithTransport()
	repo := &fieldOperationRepoMock{
		getByID:                func(int64) (*dto.FieldOperationResponse, error) { return current, nil },
		getByIDForAssignedUser: func(int64, int64) (*dto.FieldOperationResponse, error) { return current, nil },
	}
	svc := usecase.NewFieldOperationService(repo)

	if _, err := svc.StartForAssignedUser(1, 8); !errors.Is(err, usecase.ErrFieldOperationNotMainCrew) {
		t.Errorf("Ana (transport) pornește: %v", err)
	}
	if _, err := svc.StartForAssignedUser(1, 7); err != nil {
		t.Errorf("Ion (principal) pornește: %v", err)
	}

	current = harvestWithTransport()
	current.SupportCrews[0].MachineStatus = ptr("maintenance")
	if _, err := svc.Start(1, nil); !errors.Is(err, usecase.ErrFieldOperationResourcesUnavailable) {
		t.Errorf("tractorul de transport în service: %v", err)
	}

	completion := usecase.NewFieldOperationCompletionService(nil, repo, &stockMovementRepoMock{})
	if _, err := completion.CompleteForAssignedUser(1, 8, domain.FieldOperationCompletion{}, nil); !errors.Is(err, usecase.ErrFieldOperationNotMainCrew) {
		t.Errorf("Ana finalizează: %v", err)
	}
	if _, err := completion.EstimateForAssignedUser(1, 8, nil); !errors.Is(err, usecase.ErrFieldOperationNotMainCrew) {
		t.Errorf("Ana cere estimarea: %v", err)
	}
}

// La finalizare, utilajul de transport primește orele lucrării (din zilele de lucru, T61) sau pe
// cele corectate; orele corectate rămân pe echipaj.
func TestFieldOperationCompletion_CrewHours(t *testing.T) {
	db, mock := newSQLMock(t)
	current := inProgressOperation()
	current.SupportCrews = []dto.FieldOperationCrewResponse{
		{ID: 50, Role: "transport", MachineID: ptr(int64(5))},
		{ID: 51, Role: "supply", OperatorID: ptr(int64(9))},
	}
	added := map[int64]float64{}
	corrected := map[int64]float64{}
	ops := &fieldOperationRepoMock{
		getByID:         func(int64) (*dto.FieldOperationResponse, error) { return current, nil },
		addMachineHours: func(_ *sql.Tx, id int64, h float64) error { added[id] += h; return nil },
		setCrewHours: func(_ *sql.Tx, _ int64, crewID int64, h float64) error {
			corrected[crewID] = h
			return nil
		},
	}
	svc := usecase.NewFieldOperationCompletionService(db, ops, &stockMovementRepoMock{})

	mock.ExpectBegin()
	mock.ExpectCommit()
	if _, err := svc.Complete(1, domain.FieldOperationCompletion{MachineHours: ptr(9.0)}, nil); err != nil {
		t.Fatal(err)
	}
	if added[4] != 9 || added[5] != 9 || len(corrected) != 0 {
		t.Errorf("implicit, orele lucrării: %v, %v", added, corrected)
	}

	// T61: fără ore tastate, utilajele primesc orele din zilele de lucru
	added = map[int64]float64{}
	ops.workedHoursSinceMeter = func(_ *sql.Tx, _ int64, machineID int64) (float64, error) {
		if machineID == 5 {
			return 4.5, nil // transportul are o citire de bord după prima zi
		}
		return 14.5, nil
	}
	mock.ExpectBegin()
	mock.ExpectCommit()
	if _, err := svc.Complete(1, domain.FieldOperationCompletion{}, nil); err != nil {
		t.Fatal(err)
	}
	if added[4] != 14.5 || added[5] != 4.5 {
		t.Errorf("orele din zilele de lucru, după ultima citire de bord: %v", added)
	}

	added = map[int64]float64{}
	mock.ExpectBegin()
	mock.ExpectCommit()
	if _, err := svc.Complete(1, domain.FieldOperationCompletion{MachineHours: ptr(9.0), CrewHours: []domain.CrewHours{{CrewID: 50, MachineHours: 6.5}}}, nil); err != nil {
		t.Fatal(err)
	}
	if added[4] != 9 || added[5] != 6.5 || corrected[50] != 6.5 {
		t.Errorf("ore corectate: %v, %v", added, corrected)
	}

	for name, hours := range map[string][]domain.CrewHours{
		"echipaj străin": {{CrewID: 99, MachineHours: 1}},
		"ore negative":   {{CrewID: 50, MachineHours: -1}},
	} {
		if _, err := svc.Complete(1, domain.FieldOperationCompletion{CrewHours: hours}, nil); !errors.Is(err, usecase.ErrFieldOperationNotCompletable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("așteptări sqlmock: %v", err)
	}
}
