package usecase_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/dto"
	"agri-api/internal/repository"
	"agri-api/internal/usecase"
)

// T143: recoltarea și închiderea culturii nu pot fi înaintea semănatului; în aceeași zi, da.
func TestCropService_DatesAfterPlanting(t *testing.T) {
	saved := &domain.FieldCrop{ID: 8, FieldID: "f1", SeasonID: 1, CropID: 1, Status: domain.FieldCropStatusOpen, PlantedAt: ptr("2026-10-01")}
	repo := &cropRepoMock{
		getSeasonByID:    func(id int64) (*domain.Season, error) { return &domain.Season{ID: id}, nil },
		getCropByID:      func(id int64) (*domain.Crop, error) { return &domain.Crop{ID: id}, nil },
		getFieldCropByID: func(int64) (*domain.FieldCrop, error) { copy := *saved; return &copy, nil },
	}
	db, mock := newSQLMock(t)
	svc := usecase.NewCropService(repo, &fieldRepoMock{getByID: func(id string) (*domain.Field, error) {
		return &domain.Field{ID: id, AreaHa: ptr(5.0)}, nil
	}}, db, nil)
	item := func(planted, harvested *string) *domain.FieldCrop {
		return &domain.FieldCrop{FieldID: "f1", SeasonID: 1, CropID: 1, PlantedAt: planted, HarvestedAt: harvested}
	}
	refused := func(what string, err error, message string) {
		t.Helper()
		if !errors.Is(err, usecase.ErrCropInvalid) || !strings.Contains(err.Error(), message) {
			t.Errorf("%s: %v", what, err)
		}
	}

	_, err := svc.CreateFieldCrop(item(ptr("2026-10-01"), ptr("2020-01-01")))
	refused("creare", err, "data recoltării (01.01.2020) este înaintea semănatului (01.10.2026)")
	_, err = svc.UpdateFieldCrop(8, item(ptr("2026-10-01"), ptr("2026-09-30")))
	refused("editare", err, "data recoltării (30.09.2026)")
	for _, c := range []*domain.FieldCrop{
		item(ptr("2026-10-01"), ptr("2026-10-01")), item(ptr("2026-10-01"), nil),
		item(nil, ptr("2020-01-01")), item(ptr(" "), ptr("2020-01-01")),
	} {
		if _, err := svc.CreateFieldCrop(c); err != nil {
			t.Errorf("date permise: %v", err)
		}
	}

	_, err = svc.CloseFieldCrop(8, domain.FieldCropClose{Status: domain.FieldCropStatusClosed, ClosedAt: "2026-09-30"}, nil)
	refused("închidere", err, "data închiderii (30.09.2026) este înaintea semănatului (01.10.2026)")
	mock.ExpectBegin()
	mock.ExpectCommit()
	if _, err := svc.CloseFieldCrop(8, domain.FieldCropClose{Status: domain.FieldCropStatusClosed, ClosedAt: "2026-10-01"}, nil); err != nil {
		t.Errorf("închidere în ziua semănatului: %v", err)
	}
	// pe o cultură închisă, semănatul nu se poate muta după închidere
	saved.Status, saved.ClosedAt = domain.FieldCropStatusClosed, ptr("2026-11-01")
	_, err = svc.UpdateFieldCrop(8, item(ptr("2026-12-01"), nil))
	refused("semănat după închidere", err, "data închiderii (01.11.2026)")
}

// T143: finalizarea nu poate fi în viitor; ceasul telefonului poate fi cu cel mult 5 minute înainte.
func TestCompletion_EndNotInFuture(t *testing.T) {
	db, mock := newSQLMock(t)
	start := time.Now().Add(-2 * time.Hour)
	ops := &fieldOperationRepoMock{getByID: func(id int64) (*dto.FieldOperationResponse, error) {
		return &dto.FieldOperationResponse{ID: id, FieldID: "f1", Status: string(domain.FieldOperationStatusInProgress), ActualStartAt: &start}, nil
	}}
	svc := usecase.NewFieldOperationCompletionService(db, ops, &stockMovementRepoMock{})
	complete := func(at time.Time) error {
		_, err := svc.Complete(1, domain.FieldOperationCompletion{ActualEndAt: &at}, nil)
		return err
	}

	for _, at := range []time.Time{time.Now().Add(10 * time.Minute), time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)} {
		if err := complete(at); !errors.Is(err, usecase.ErrFieldOperationNotCompletable) || !strings.Contains(err.Error(), "în viitor") {
			t.Errorf("finalizare la %s: %v", at, err)
		}
	}
	for _, at := range []time.Time{time.Now().Add(2 * time.Minute), time.Now().Add(-time.Hour)} {
		mock.ExpectBegin()
		mock.ExpectCommit()
		if err := complete(at); err != nil {
			t.Errorf("finalizare la %s: %v", at, err)
		}
	}
}

func TestResourceService_NameTaken(t *testing.T) {
	repo := &resourceRepoMock{
		getByID: func(id int64) (*domain.Resource, error) {
			return &domain.Resource{ID: id, Name: "Uree", Unit: "kg"}, nil
		},
		create: func(*domain.Resource) error { return repository.ErrResourceNameTaken },
		update: func(int64, *domain.Resource) error { return repository.ErrResourceNameTaken },
	}
	svc := usecase.NewResourceService(repo)
	input := func() *domain.Resource {
		return &domain.Resource{Name: " motorină ", Category: domain.ResourceCategoryFuel, Unit: "L"}
	}
	_, createErr := svc.CreateResource(input())
	_, updateErr := svc.UpdateResource(1, input())
	for what, err := range map[string]error{"creare": createErr, "redenumire": updateErr} {
		var taken *usecase.ResourceNameTakenError
		if !errors.As(err, &taken) || err.Error() != "Există deja o resursă cu numele „motorină”." {
			t.Errorf("%s: %v", what, err)
		}
	}
}
