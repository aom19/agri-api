package usecase

import (
	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type ProfileService struct {
	users     repository.UserRepository
	uploadDir string
	baseURL   string
}

func NewProfileService(users repository.UserRepository, uploadDir, baseURL string) *ProfileService {
	return &ProfileService{users: users, uploadDir: uploadDir, baseURL: baseURL}
}

func (svc *ProfileService) GetProfile(userID int64) (*domain.UserProfile, error) {
	return svc.users.GetProfile(userID)
}

func (svc *ProfileService) UpdateProfile(userID int64, firstName, lastName string, dob *time.Time) (*domain.UserProfile, error) {
	profile := &domain.UserProfile{
		UserID:      userID,
		FirstName:   firstName,
		LastName:    lastName,
		DateOfBirth: dob,
	}

	// Preserve existing photo
	existing, err := svc.users.GetProfile(userID)
	if err == nil && existing != nil {
		profile.ProfilePhoto = existing.ProfilePhoto
	}

	if err := svc.users.UpsertProfile(profile); err != nil {
		return nil, err
	}
	return svc.users.GetProfile(userID)
}

// ErrPhotoInvalid: fișierul trimis nu poate fi poză de profil.
var ErrPhotoInvalid = errors.New("Poza nu poate fi folosită")

const maxPhotoBytes = 5 * 1024 * 1024

// photoExtensions: extensiile acceptate în numele fișierului; aparatele foto le scriu adesea cu
// majuscule (T141).
var photoExtensions = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true}

// photoTypes: tipurile acceptate după conținut, cu extensia sub care se salvează fișierul.
var photoTypes = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp"}

// UploadPhoto salvează poza de profil. Contează conținutul, nu doar numele: un fișier care nu e
// imagine e refuzat, iar extensia salvată e cea a conținutului.
func (svc *ProfileService) UploadPhoto(userID int64, file multipart.File, header *multipart.FileHeader) (string, error) {
	if ext := filepath.Ext(header.Filename); !photoExtensions[strings.ToLower(ext)] {
		return "", photoError("tip de fișier neacceptat: %q; alege o poză JPG, PNG sau WEBP", ext)
	}
	if header.Size > maxPhotoBytes {
		return "", photoError("fișierul depășește limita de 5MB")
	}
	head := make([]byte, 512)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	ext, ok := photoTypes[http.DetectContentType(head[:n])]
	if !ok {
		return "", photoError("fișierul nu este o imagine JPG, PNG sau WEBP")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

	// citit înainte de salvare: cu un profil necitit, numele s-ar suprascrie cu gol
	profile, err := svc.users.GetProfile(userID)
	if err != nil {
		return "", err
	}
	if profile == nil {
		profile = &domain.UserProfile{UserID: userID}
	}

	if err := os.MkdirAll(svc.uploadDir, 0755); err != nil {
		return "", err
	}
	filename := fmt.Sprintf("%d_%d%s", userID, time.Now().UnixNano(), ext)
	dst := filepath.Join(svc.uploadDir, filename)
	if err := writePhoto(dst, file); err != nil {
		_ = os.Remove(dst)
		return "", err
	}

	profile.ProfilePhoto = fmt.Sprintf("%s/uploads/avatars/%s", svc.baseURL, filename)
	if err := svc.users.UpsertProfile(profile); err != nil {
		_ = os.Remove(dst)
		return "", err
	}
	return profile.ProfilePhoto, nil
}

func photoError(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrPhotoInvalid}, args...)...)
}

func writePhoto(dst string, file io.Reader) error {
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, file); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
