package repository

import (
	"errors"
	"fmt"
)

// ErrDuplicateEntry semnalează încălcarea unei constrângeri de unicitate în baza de date.
var ErrDuplicateEntry = errors.New("înregistrare duplicată")

// InUseError semnalează o ștergere refuzată de baza de date pentru că rândul are istoric
// (vezi „Ștergere” în README). Mesajul spune ce istoric îl ține.
type InUseError struct {
	Reason string
}

func (e *InUseError) Error() string { return e.Reason }

// ErrForeignKeyViolation semnalează o referință către o înregistrare inexistentă.
var ErrForeignKeyViolation = errors.New("referință inexistentă")

// BatchItemError spune care element dintr-o listă salvată deodată a eșuat (Index pornește de la 0).
type BatchItemError struct {
	Index int
	Err   error
}

func (e *BatchItemError) Error() string { return fmt.Sprintf("elementul %d: %v", e.Index+1, e.Err) }

func (e *BatchItemError) Unwrap() error { return e.Err }
