package usecase_test

import (
	"errors"
	"strings"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"
)

// operationPackageRepoMock ține pachetele în memorie; template-urile active sunt cele din `active`.
type operationPackageRepoMock struct {
	packages map[int64]*domain.OperationPackage
	active   map[int64]bool
	nextID   int64
	saveErr  error
}

func newPackageRepo(activeTemplates ...int64) *operationPackageRepoMock {
	m := &operationPackageRepoMock{packages: map[int64]*domain.OperationPackage{}, active: map[int64]bool{}}
	for _, id := range activeTemplates {
		m.active[id] = true
	}
	return m
}

func (m *operationPackageRepoMock) List() ([]domain.OperationPackage, error) {
	items := make([]domain.OperationPackage, 0, len(m.packages))
	for _, pkg := range m.packages {
		items = append(items, *pkg)
	}
	return items, nil
}

func (m *operationPackageRepoMock) GetByID(id int64) (*domain.OperationPackage, error) {
	if pkg, ok := m.packages[id]; ok {
		copied := *pkg
		return &copied, nil
	}
	return nil, nil
}

func (m *operationPackageRepoMock) Create(pkg *domain.OperationPackage) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.nextID++
	pkg.ID = m.nextID
	copied := *pkg
	m.packages[pkg.ID] = &copied
	return nil
}

func (m *operationPackageRepoMock) Update(pkg *domain.OperationPackage) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	copied := *pkg
	m.packages[pkg.ID] = &copied
	return nil
}

func (m *operationPackageRepoMock) Delete(id int64) (bool, error) {
	if _, ok := m.packages[id]; !ok {
		return false, nil
	}
	delete(m.packages, id)
	return true, nil
}

func (m *operationPackageRepoMock) ActiveTemplates(ids []int64) (map[int64]bool, error) {
	result := map[int64]bool{}
	for _, id := range ids {
		if m.active[id] {
			result[id] = true
		}
	}
	return result, nil
}

func steps(pairs ...[2]int) []domain.OperationPackageStep {
	items := make([]domain.OperationPackageStep, 0, len(pairs))
	for _, p := range pairs {
		items = append(items, domain.OperationPackageStep{TemplateID: int64(p[0]), OffsetDays: p[1]})
	}
	return items
}

func TestOperationPackageService_Validate(t *testing.T) {
	tooMany := make([][2]int, domain.MaxPackageSteps+1)
	for i := range tooMany {
		tooMany[i] = [2]int{1, 0}
	}
	cases := map[string]*domain.OperationPackage{
		"nume gol":             {Name: "  ", Steps: steps([2]int{1, 0})},
		"nume prea lung":       {Name: strings.Repeat("a", 121), Steps: steps([2]int{1, 0})},
		"descriere prea lungă": {Name: "P", Description: strings.Repeat("d", 1001), Steps: steps([2]int{1, 0})},
		"fără lucrări":         {Name: "P"},
		"prea multe lucrări":   {Name: "P", Steps: steps(tooMany...)},
		"template lipsă":       {Name: "P", Steps: steps([2]int{0, 0})},
		"zi negativă":          {Name: "P", Steps: steps([2]int{1, -1})},
		"zi prea mare":         {Name: "P", Steps: steps([2]int{1, 366})},
		"zile descrescătoare":  {Name: "P", Steps: steps([2]int{1, 3}, [2]int{2, 1})},
		"template șters":       {Name: "P", Steps: steps([2]int{1, 0}, [2]int{9, 1})},
	}
	for name, pkg := range cases {
		svc := usecase.NewOperationPackageService(newPackageRepo(1, 2))
		if _, err := svc.Create(pkg); !errors.Is(err, usecase.ErrOperationPackageInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	svc := usecase.NewOperationPackageService(newPackageRepo())
	if _, err := svc.Create(nil); !errors.Is(err, usecase.ErrOperationPackageInvalid) {
		t.Errorf("nil: %v", err)
	}
}

func TestOperationPackageService_CRUD(t *testing.T) {
	repo := newPackageRepo(1, 2)
	svc := usecase.NewOperationPackageService(repo)

	created, err := svc.Create(&domain.OperationPackage{
		Name: "  Lucernă, o coasă ", Description: " coasa 1 ",
		Steps: steps([2]int{1, 0}, [2]int{2, 0}, [2]int{2, 2}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "Lucernă, o coasă" || created.Description != "coasa 1" || len(created.Steps) != 3 {
		t.Fatalf("pachet salvat greșit: %+v", created)
	}

	updated, err := svc.Update(created.ID, &domain.OperationPackage{Name: "Lucernă", Steps: steps([2]int{1, 0})})
	if err != nil || updated.Name != "Lucernă" || len(updated.Steps) != 1 {
		t.Fatalf("actualizare: %+v %v", updated, err)
	}
	if _, err := svc.Update(99, &domain.OperationPackage{Name: "X", Steps: steps([2]int{1, 0})}); !errors.Is(err, usecase.ErrOperationPackageNotFound) {
		t.Errorf("actualizarea unui pachet lipsă: %v", err)
	}

	repo.saveErr = repository.ErrDuplicateEntry
	if _, err := svc.Create(&domain.OperationPackage{Name: "Lucernă", Steps: steps([2]int{1, 0})}); !errors.Is(err, usecase.ErrOperationPackageNameUsed) {
		t.Errorf("nume folosit: %v", err)
	}
	repo.saveErr = nil

	if err := svc.Delete(created.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(created.ID); !errors.Is(err, usecase.ErrOperationPackageNotFound) {
		t.Errorf("a doua ștergere: %v", err)
	}
	if _, err := svc.Get(created.ID); !errors.Is(err, usecase.ErrOperationPackageNotFound) {
		t.Errorf("pachet șters: %v", err)
	}
}

func TestFieldOperationService_CreateMany(t *testing.T) {
	var nextID int64
	failAt := -1
	repo := &fieldOperationRepoMock{
		create: func(op *domain.FieldOperation) error {
			if int(nextID) == failAt {
				return errors.New("baza a căzut")
			}
			nextID++
			op.ID = nextID
			return nil
		},
		getByID: func(id int64) (*dto.FieldOperationResponse, error) {
			return &dto.FieldOperationResponse{ID: id, Status: "planned"}, nil
		},
	}
	svc := usecase.NewFieldOperationService(repo)
	valid := func() *domain.FieldOperation {
		return &domain.FieldOperation{FieldID: "f", OperationTemplateID: ptr(int64(1))}
	}

	items, err := svc.CreateMany([]*domain.FieldOperation{valid(), valid(), valid()})
	if err != nil || len(items) != 3 || items[2].ID != 3 {
		t.Fatalf("creare: %+v %v", items, err)
	}

	if _, err := svc.CreateMany(nil); !errors.Is(err, usecase.ErrFieldOperationBatchSize) {
		t.Errorf("listă goală: %v", err)
	}
	tooMany := make([]*domain.FieldOperation, usecase.MaxFieldOperationBatch+1)
	if _, err := svc.CreateMany(tooMany); !errors.Is(err, usecase.ErrFieldOperationBatchSize) {
		t.Errorf("listă prea lungă: %v", err)
	}

	// o lucrare invalidă oprește tot lotul înainte de salvare și își spune poziția
	nextID = 0
	_, err = svc.CreateMany([]*domain.FieldOperation{valid(), {OperationTemplateID: ptr(int64(1))}})
	var batchErr *usecase.FieldOperationBatchError
	if !errors.As(err, &batchErr) || batchErr.Index != 1 || !errors.Is(err, usecase.ErrFieldOperationFieldRequired) {
		t.Fatalf("lucrare invalidă: %v", err)
	}
	if nextID != 0 {
		t.Errorf("s-au salvat %d lucrări dintr-un lot invalid", nextID)
	}

	started := valid()
	started.Status = domain.FieldOperationStatusInProgress
	if _, err := svc.CreateMany([]*domain.FieldOperation{started}); !errors.Is(err, usecase.ErrFieldOperationInvalidStatus) {
		t.Errorf("lucrare pornită: %v", err)
	}

	// eroarea de salvare își păstrează poziția din listă
	nextID, failAt = 0, 2
	_, err = svc.CreateMany([]*domain.FieldOperation{valid(), valid(), valid()})
	if !errors.As(err, &batchErr) || batchErr.Index != 2 {
		t.Fatalf("eșec la salvare: %v", err)
	}
}
