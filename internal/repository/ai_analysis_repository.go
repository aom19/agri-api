package repository

import "agri-api/internal/domain"

// AiAnalysisRepository citește datele agregate pentru analiza AI (T24) și salvează analizele.
// Calculele (pe hectar, pe tonă, norme, economii) se fac în usecase.AiAnalysisService.
type AiAnalysisRepository interface {
	// GetSeasonRows întoarce culturile pe terenuri ale sezonului, cu consumurile reale, consumurile
	// normate, lucrările și utilajele lucrărilor finalizate.
	GetSeasonRows(seasonID int64) (*domain.AiSeasonRows, error)
	// GetPreviousSeason întoarce sezonul care începe imediat înaintea celui dat; nil dacă nu există.
	GetPreviousSeason(seasonID int64) (*domain.Season, error)
	Create(analysis *domain.AiAnalysis, createdBy *int64) error
	// List întoarce analizele salvate (cele mai noi întâi), fără datele trimise; seasonID 0 = toate.
	List(seasonID int64) ([]domain.AiAnalysis, error)
	// GetByID întoarce analiza cu datele trimise; nil dacă nu există.
	GetByID(id int64) (*domain.AiAnalysis, error)
}
