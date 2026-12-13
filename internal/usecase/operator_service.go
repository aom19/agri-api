package usecase

import (
	"agri-api/internal/auth"
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"errors"
	"strings"
)

// MinTemporaryPasswordLength: lungimea minimă a parolei provizorii (T68).
const MinTemporaryPasswordLength = 8

var (
	ErrOperatorNotFound = errors.New("operator not found")
	ErrOperatorInvalid  = errors.New("operator invalid")
)

// OperatorService gestionează operatorii: utilizatori cu rolul `operator`, cu profilul lor.
type OperatorService struct {
	operatorRepo repository.OperatorRepository
	sessions     SessionRevoker
}

// WithSessionRevoker închide sesiunile operatorului la dezactivare (T100) și la primirea unei
// parole provizorii (T130).
func (operatorService *OperatorService) WithSessionRevoker(sessions SessionRevoker) *OperatorService {
	operatorService.sessions = sessions
	return operatorService
}

func NewOperatorService(operatorRepo repository.OperatorRepository) *OperatorService {
	return &OperatorService{operatorRepo: operatorRepo}
}

// ListOperators întoarce operatorii filtrați și, cu page, doar pagina cerută și totalul.
func (operatorService *OperatorService) ListOperators(filter domain.ListFilter, page *domain.PageRequest) ([]domain.Operator, int, error) {
	return operatorService.operatorRepo.List(filter, page)
}

// GetOperators returnează toți operatorii, inclusiv cei dezactivați.
func (operatorService *OperatorService) GetOperators() ([]domain.Operator, error) {
	return operatorService.operatorRepo.GetAll()
}

// GetOperatorByID returnează operatorul (după id-ul contului) sau nil dacă nu există.
func (operatorService *OperatorService) GetOperatorByID(id int64) (*domain.Operator, error) {
	return operatorService.operatorRepo.GetByID(id)
}

// CreateOperator creează contul și profilul operatorului. Cu parolă provizorie (T68), operatorul
// intră imediat cu telefonul sau e-mailul; fără, contul nu are parolă utilizabilă.
func (operatorService *OperatorService) CreateOperator(operator *domain.Operator) (*domain.Operator, error) {
	if err := validateOperator(operator); err != nil {
		return nil, err
	}
	password := operator.TemporaryPassword
	if password != "" {
		if err := validateTemporaryPassword(operator, password); err != nil {
			return nil, err
		}
	}
	if err := operatorService.operatorRepo.Create(operator); err != nil {
		return nil, mapOperatorError(err)
	}
	if password != "" {
		if err := operatorService.storeTemporaryPassword(operator.ID, password); err != nil {
			return nil, err
		}
	}
	return operatorService.operatorRepo.GetByID(operator.ID)
}

// SetTemporaryPassword pune o parolă provizorie operatorului (T68): o folosește la prima intrare,
// cu telefonul sau e-mailul, și e obligat s-o schimbe. Sesiunile lui deschise se închid.
func (operatorService *OperatorService) SetTemporaryPassword(id int64, password string) (*domain.Operator, error) {
	operator, err := operatorService.operatorRepo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if operator == nil {
		return nil, ErrOperatorNotFound
	}
	if err := validateTemporaryPassword(operator, password); err != nil {
		return nil, err
	}
	if err := operatorService.storeTemporaryPassword(id, password); err != nil {
		return nil, err
	}
	operatorService.closeSessions(id)
	return operatorService.operatorRepo.GetByID(id)
}

func (operatorService *OperatorService) storeTemporaryPassword(id int64, password string) error {
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	return operatorService.operatorRepo.SetTemporaryPassword(id, hash)
}

func validateTemporaryPassword(operator *domain.Operator, password string) error {
	if len([]rune(password)) < MinTemporaryPasswordLength {
		return errors.Join(ErrOperatorInvalid, errors.New("parola provizorie trebuie să aibă cel puțin 8 caractere"))
	}
	if strings.TrimSpace(operator.Phone) == "" && strings.TrimSpace(operator.Email) == "" {
		return errors.Join(ErrOperatorInvalid, errors.New("adaugă întâi telefonul operatorului: cu el se autentifică"))
	}
	return nil
}

// UpdateOperator actualizează e-mailul contului și profilul operatorului.
func (operatorService *OperatorService) UpdateOperator(id int64, operator *domain.Operator) (*domain.Operator, error) {
	if err := validateOperator(operator); err != nil {
		return nil, err
	}
	if err := operatorService.ensureExists(id); err != nil {
		return nil, err
	}
	if err := operatorService.operatorRepo.Update(id, operator); err != nil {
		return nil, mapOperatorError(err)
	}
	return operatorService.operatorRepo.GetByID(id)
}

// DeleteOperator dezactivează contul. Lucrările asignate îl păstrează ca operator.
func (operatorService *OperatorService) DeleteOperator(id int64) error {
	_, err := operatorService.setActive(id, false)
	return err
}

// DisableOperator dezactivează contul operatorului.
func (operatorService *OperatorService) DisableOperator(id int64) (*domain.Operator, error) {
	return operatorService.setActive(id, false)
}

// EnableOperator reactivează contul operatorului.
func (operatorService *OperatorService) EnableOperator(id int64) (*domain.Operator, error) {
	return operatorService.setActive(id, true)
}

func (operatorService *OperatorService) setActive(id int64, active bool) (*domain.Operator, error) {
	if err := operatorService.ensureExists(id); err != nil {
		return nil, err
	}
	if err := operatorService.operatorRepo.SetActive(id, active); err != nil {
		return nil, err
	}
	// contul dezactivat iese imediat din aplicație, de pe toate dispozitivele (T100)
	if !active {
		operatorService.closeSessions(id)
	}
	return operatorService.operatorRepo.GetByID(id)
}

// closeSessions deconectează imediat operatorul, de pe toate dispozitivele.
func (operatorService *OperatorService) closeSessions(id int64) {
	if operatorService.sessions != nil {
		operatorService.sessions.RevokeAllSessions(id)
	}
}

func (operatorService *OperatorService) ensureExists(id int64) error {
	existing, err := operatorService.operatorRepo.GetByID(id)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrOperatorNotFound
	}
	return nil
}

func validateOperator(operator *domain.Operator) error {
	if operator == nil || strings.TrimSpace(operator.FirstName) == "" {
		return errors.Join(ErrOperatorInvalid, errors.New("prenumele este obligatoriu"))
	}
	if operator.WorkHoursPerDay != nil && (*operator.WorkHoursPerDay < 0.5 || *operator.WorkHoursPerDay > 16) {
		return errors.Join(ErrOperatorInvalid, errors.New("programul trebuie să fie între 0,5 și 16 ore pe zi"))
	}
	if operator.HourlyRate != nil && (*operator.HourlyRate < 0 || *operator.HourlyRate > 10000) {
		return errors.Join(ErrOperatorInvalid, errors.New("tariful pe oră trebuie să fie între 0 și 10.000 lei"))
	}
	if domain.IsPlaceholderEmail(operator.Email) {
		return errors.Join(ErrOperatorInvalid, errors.New("adresa de e-mail nu este validă"))
	}
	if phone := strings.TrimSpace(operator.Phone); phone != "" {
		if digits := domain.PhoneDigits(phone); digits < 6 || digits > 15 {
			return errors.Join(ErrOperatorInvalid, errors.New("numărul de telefon nu este valid"))
		}
	}
	return nil
}

func mapOperatorError(err error) error {
	if errors.Is(err, repository.ErrEmailTaken) {
		return errors.Join(ErrOperatorInvalid, errors.New("adresa de e-mail aparține altui cont"))
	}
	if errors.Is(err, repository.ErrPhoneTaken) {
		return errors.Join(ErrOperatorInvalid, errors.New("numărul de telefon aparține altui cont"))
	}
	return err
}
