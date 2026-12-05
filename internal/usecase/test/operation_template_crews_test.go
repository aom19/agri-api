package usecase_test

import (
	"errors"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"
)

// T56: template-ul propune echipaje de sprijin; rolul, tipurile și numărul se verifică.
func TestOperationService_TemplateSupportCrews(t *testing.T) {
	svc, templates := newOperationService()
	var saved []domain.TemplateCrew
	calls := 0
	templates.setSupportCrews = func(_ int64, crews []domain.TemplateCrew) error { saved = crews; calls++; return nil }

	transport := domain.TemplateCrew{
		Role: domain.CrewRoleTransport, MachineTypes: []string{"tractor", "small_truck"}, ImplementTypes: []string{"trailer"},
		MinCount: 1, MaxCount: 2,
	}
	base := domain.OperationTemplate{Name: "Recoltare grâu", Unit: "ha", OperationType: domain.OperationTypeHarvesting}

	withCrews := base
	withCrews.SupportCrews = []domain.TemplateCrew{transport}
	if _, err := svc.CreateTemplate(&withCrews); err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0].MaxCount != 2 {
		t.Errorf("echipajele salvate: %+v", saved)
	}

	// la editare, fără câmp (nil) echipajele rămân neschimbate; lista goală le șterge
	calls = 0
	if _, err := svc.UpdateTemplate(1, &base); err != nil || calls != 0 {
		t.Errorf("fără support_crews nu se ating echipajele: %v, %d apeluri", err, calls)
	}
	cleared := base
	cleared.SupportCrews = []domain.TemplateCrew{}
	if _, err := svc.UpdateTemplate(1, &cleared); err != nil || calls != 1 || len(saved) != 0 {
		t.Errorf("lista goală șterge echipajele: %v, %+v", err, saved)
	}

	invalid := map[string]domain.TemplateCrew{
		"rol principal":     {Role: domain.CrewRoleMain, MinCount: 1, MaxCount: 1},
		"rol necunoscut":    {Role: "escort", MinCount: 1, MaxCount: 1},
		"utilaj necunoscut": {Role: domain.CrewRoleTransport, MachineTypes: []string{"rocket"}, MinCount: 1, MaxCount: 1},
		"echipament greșit": {Role: domain.CrewRoleSupply, ImplementTypes: []string{"bucket"}, MinCount: 0, MaxCount: 1},
		"minim peste maxim": {Role: domain.CrewRoleTransport, MinCount: 3, MaxCount: 2},
		"maxim zero":        {Role: domain.CrewRoleTransport, MinCount: 0, MaxCount: 0},
		"maxim prea mare":   {Role: domain.CrewRoleTransport, MinCount: 1, MaxCount: 11},
		"minim negativ":     {Role: domain.CrewRoleTransport, MinCount: -1, MaxCount: 1},
	}
	for name, crew := range invalid {
		input := base
		input.SupportCrews = []domain.TemplateCrew{crew}
		if _, err := svc.CreateTemplate(&input); !errors.Is(err, usecase.ErrInvalidTemplateCrew) {
			t.Errorf("create %s trebuia refuzat: %v", name, err)
		}
		if _, err := svc.UpdateTemplate(1, &input); !errors.Is(err, usecase.ErrInvalidTemplateCrew) {
			t.Errorf("update %s trebuia refuzat: %v", name, err)
		}
	}

	tooMany := base
	for i := 0; i <= domain.MaxSupportCrews; i++ {
		tooMany.SupportCrews = append(tooMany.SupportCrews, transport)
	}
	if _, err := svc.CreateTemplate(&tooMany); !errors.Is(err, usecase.ErrInvalidTemplateCrew) {
		t.Errorf("prea multe echipaje: %v", err)
	}
}
