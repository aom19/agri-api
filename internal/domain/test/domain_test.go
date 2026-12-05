package domain_test

import (
	"testing"

	"agri-api/internal/domain"
)

func TestEnumValidation(t *testing.T) {
	if !domain.MachineTypeTractor.IsValid() || domain.MachineType("barca").IsValid() {
		t.Error("MachineType.IsValid")
	}
	if !domain.FuelTypeDiesel.IsValid() || domain.FuelType("carbune").IsValid() {
		t.Error("FuelType.IsValid")
	}
	if !domain.ImplementTypePlow.IsValid() || domain.ImplementType("x").IsValid() {
		t.Error("ImplementType.IsValid")
	}
	if !domain.AssetStatusMaintenance.IsValid() || domain.AssetStatus("pierdut").IsValid() || !domain.AssetStatusActive.IsValid() {
		t.Error("AssetStatus.IsValid")
	}
	if !domain.ResourceCategoryHarvest.IsValid() || domain.ResourceCategory("gaz").IsValid() {
		t.Error("ResourceCategory.IsValid")
	}
	if !domain.OperationTypeSeeding.IsValid() || domain.OperationType("mulching").IsValid() || domain.OperationType("").IsValid() {
		t.Error("OperationType.IsValid")
	}
	for _, ot := range domain.OperationTypes {
		if !ot.IsValid() || ot.Label() == string(ot) {
			t.Errorf("tipul %q nu are etichetă", ot)
		}
	}
	if domain.OperationType("mulching").Label() != "mulching" {
		t.Error("un tip necunoscut rămâne codul lui")
	}
}

// T54: fiecare lucrare are o grupă, fiecare grupă are lucrări, iar OperationTypes e ordonată pe
// grupe; codurile vechi rămân valabile, în grupa lor.
func TestOperationTypes_Groups(t *testing.T) {
	last := -1
	for _, work := range domain.OperationTypes {
		group := work.Group()
		if !group.IsValid() {
			t.Errorf("%s nu are grupă", work)
		}
		if group.Order() < last {
			t.Errorf("%s nu e lângă celelalte lucrări din %s", work, group)
		}
		last = group.Order()
	}
	for _, group := range domain.OperationGroups {
		if len(group.Types()) == 0 || group.Label() == string(group) {
			t.Errorf("grupa %s fără lucrări sau fără etichetă", group)
		}
	}
	old := map[domain.OperationType]domain.OperationGroup{
		"soil_preparation": domain.OperationGroupSoilPreparation,
		"seeding":          domain.OperationGroupSeeding,
		"fertilization":    domain.OperationGroupFertilization,
		"spraying":         domain.OperationGroupCropProtection,
		"harvesting":       domain.OperationGroupHarvesting,
		"irrigation":       domain.OperationGroupMaintenance,
	}
	for work, group := range old {
		if !work.IsValid() || work.Group() != group {
			t.Errorf("codul vechi %s: valid %v, grupa %s", work, work.IsValid(), work.Group())
		}
	}
	if domain.OperationTypeBaling.Label() != "Balotat" || domain.OperationTypeBaling.Group().Label() != "Recoltare" {
		t.Error("Balotat e la Recoltare")
	}
	if domain.OperationType("mulching").Group() != "" || domain.OperationGroup("x").IsValid() {
		t.Error("un cod necunoscut nu are grupă")
	}
}

func TestFieldCrop_ComputeYield(t *testing.T) {
	fc := &domain.FieldCrop{}
	fc.ComputeYield()
	if fc.YieldPerHa != nil {
		t.Error("fără producție și suprafață, randamentul e nil")
	}
	area, production := 10.0, 45.0
	fc = &domain.FieldCrop{PlantedAreaHa: &area, ProductionTotal: &production}
	fc.ComputeYield()
	if fc.YieldPerHa == nil || *fc.YieldPerHa != 4.5 {
		t.Errorf("randament: %v", fc.YieldPerHa)
	}
	zero := 0.0
	fc.PlantedAreaHa = &zero
	fc.ComputeYield()
	if fc.YieldPerHa != nil {
		t.Error("suprafața zero nu produce randament")
	}
}
