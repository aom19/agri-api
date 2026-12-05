package postgres_test

import (
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/repository/postgres"
)

// T56: echipajele de sprijin ale template-ului se salvează în ordine și apar și în listă.
func TestOperationTemplateRepo_SupportCrews(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewOperationTemplateRepo(db)

	tpl := &domain.OperationTemplate{OperationType: domain.OperationTypeHarvesting, Name: "Recoltare grâu echipaje", Unit: "ha"}
	if err := repo.Create(tpl); err != nil {
		t.Fatal(err)
	}
	crews := []domain.TemplateCrew{
		{Role: domain.CrewRoleTransport, MachineTypes: []string{"tractor", "small_truck"}, ImplementTypes: []string{"trailer"}, MinCount: 1, MaxCount: 2},
		{Role: domain.CrewRoleSupply, MinCount: 0, MaxCount: 1},
	}
	if err := repo.SetSupportCrews(tpl.ID, crews); err != nil {
		t.Fatal(err)
	}

	got, err := repo.GetByID(tpl.ID)
	if err != nil || got == nil {
		t.Fatalf("GetByID: %v", err)
	}
	if len(got.SupportCrews) != 2 {
		t.Fatalf("echipajele: %+v", got.SupportCrews)
	}
	first, second := got.SupportCrews[0], got.SupportCrews[1]
	if first.Role != domain.CrewRoleTransport || first.MinCount != 1 || first.MaxCount != 2 ||
		len(first.MachineTypes) != 2 || len(first.ImplementTypes) != 1 {
		t.Errorf("transportul: %+v", first)
	}
	if second.Role != domain.CrewRoleSupply || second.MachineTypes == nil || len(second.MachineTypes) != 0 {
		t.Errorf("aprovizionarea, fără tipuri (orice utilaj): %+v", second)
	}

	list, _, err := repo.List(domain.ListFilter{Query: "Recoltare grâu echipaje"}, nil)
	if err != nil || len(list) != 1 || len(list[0].SupportCrews) != 2 {
		t.Fatalf("lista: %v, %+v", err, list)
	}

	// lista goală le șterge; un template fără echipaje întoarce [] (nu null)
	if err := repo.SetSupportCrews(tpl.ID, []domain.TemplateCrew{}); err != nil {
		t.Fatal(err)
	}
	got, _ = repo.GetByID(tpl.ID)
	if got.SupportCrews == nil || len(got.SupportCrews) != 0 {
		t.Errorf("după golire: %+v", got.SupportCrews)
	}
}
