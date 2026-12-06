package repository

import "agri-api/internal/domain"

// OperationPackageRepository păstrează pachetele de lucrări (T58) cu pașii lor.
type OperationPackageRepository interface {
	// List întoarce pachetele, după nume, cu pașii în ordine.
	List() ([]domain.OperationPackage, error)
	// GetByID întoarce pachetul cu pașii; nil dacă nu există sau e șters.
	GetByID(id int64) (*domain.OperationPackage, error)
	// Create și Update salvează pachetul cu pașii lui (Update îi înlocuiește), într-o tranzacție.
	// Un nume folosit de alt pachet: ErrDuplicateEntry.
	Create(pkg *domain.OperationPackage) error
	Update(pkg *domain.OperationPackage) error
	// Delete șterge pachetul (soft); false dacă nu exista.
	Delete(id int64) (bool, error)
	// ActiveTemplates întoarce, din id-urile date, template-urile existente și neșterse.
	ActiveTemplates(ids []int64) (map[int64]bool, error)
}
