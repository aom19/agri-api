package usecase_test

import (
	"errors"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/usecase"
)

func TestProfileService_GetAndUpdate(t *testing.T) {
	saved := map[int64]*domain.UserProfile{1: {UserID: 1, ProfilePhoto: "http://x/old.png"}}
	users := &userRepoMock{
		getProfile:    func(id int64) (*domain.UserProfile, error) { return saved[id], nil },
		upsertProfile: func(p *domain.UserProfile) error { saved[p.UserID] = p; return nil },
	}
	svc := usecase.NewProfileService(users, t.TempDir(), "http://api")

	if p, err := svc.GetProfile(1); err != nil || p.UserID != 1 {
		t.Errorf("GetProfile: %v", err)
	}

	dob := time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC)
	updated, err := svc.UpdateProfile(1, "Ana", "Pop", &dob)
	if err != nil || updated.FirstName != "Ana" || updated.ProfilePhoto != "http://x/old.png" {
		t.Fatalf("UpdateProfile trebuie să păstreze poza: %v, %+v", err, updated)
	}
	if _, err := svc.UpdateProfile(2, "Ion", "", nil); err != nil || saved[2].ProfilePhoto != "" {
		t.Errorf("UpdateProfile pentru profil nou: %v", err)
	}

	users.upsertProfile = func(*domain.UserProfile) error { return errors.New("db down") }
	if _, err := svc.UpdateProfile(1, "x", "y", nil); err == nil {
		t.Error("eroarea de salvare trebuie propagată")
	}
}

// photoFile scrie conținutul într-un fișier temporar, ca la încărcarea din browser.
func photoFile(t *testing.T, content string) *os.File {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "photo-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	return f
}

const (
	pngBytes  = "\x89PNG\x0D\x0A\x1A\x0A restul pozei"
	jpegBytes = "\xFF\xD8\xFF\xE0 restul pozei"
	webpBytes = "RIFF\x10\x00\x00\x00WEBPVP8 restul pozei"
)

// T141: extensia poate fi cu majuscule, dar conținutul trebuie să fie o imagine.
func TestProfileService_UploadPhoto(t *testing.T) {
	saved := map[int64]*domain.UserProfile{}
	users := &userRepoMock{
		getProfile:    func(id int64) (*domain.UserProfile, error) { return saved[id], nil },
		upsertProfile: func(p *domain.UserProfile) error { saved[p.UserID] = p; return nil },
	}
	dir := filepath.Join(t.TempDir(), "avatars")
	svc := usecase.NewProfileService(users, dir, "http://api")
	upload := func(name, content string, size int64) (string, error) {
		return svc.UploadPhoto(1, photoFile(t, content), &multipart.FileHeader{Filename: name, Size: size})
	}
	files := func() int {
		entries, _ := os.ReadDir(dir)
		return len(entries)
	}

	for name, refused := range map[string]struct {
		file, content string
		size          int64
	}{
		"extensie neacceptată":        {"a.gif", pngBytes, 10},
		"prea mare":                   {"a.png", pngBytes, 6 * 1024 * 1024},
		"nu e imagine":                {"a.jpg", "<html><script>alert(1)</script></html>", 10},
		"gol":                         {"a.png", "", 0},
		"altă imagine, nume potrivit": {"a.png", "GIF89a restul pozei", 10},
	} {
		if _, err := upload(refused.file, refused.content, refused.size); !errors.Is(err, usecase.ErrPhotoInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if files() != 0 || saved[1] != nil {
		t.Error("un fișier refuzat nu se salvează")
	}

	for i, c := range []struct{ file, content, ext string }{
		{"a.png", pngBytes, ".png"},
		{"IMG_1.JPG", jpegBytes, ".jpg"},
		{"IMG_2.Jpeg", jpegBytes, ".jpg"},
		{"poza.PNG", pngBytes, ".png"},
		{"poza.WEBP", webpBytes, ".webp"},
		{"redenumita.jpg", pngBytes, ".png"}, // extensia salvată e a conținutului
	} {
		url, err := upload(c.file, c.content, int64(len(c.content)))
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		if !strings.HasPrefix(url, "http://api/uploads/avatars/1_") || !strings.HasSuffix(url, c.ext) {
			t.Errorf("%s: URL greșit: %s", c.file, url)
		}
		if saved[1] == nil || saved[1].ProfilePhoto != url {
			t.Errorf("%s: profilul trebuie actualizat cu noua poză", c.file)
		}
		content, err := os.ReadFile(filepath.Join(dir, filepath.Base(url)))
		if err != nil || string(content) != c.content {
			t.Errorf("%s: fișierul trebuie scris întreg: %v", c.file, err)
		}
		if files() != i+1 {
			t.Errorf("%s: am %d fișiere", c.file, files())
		}
	}

	// o eroare din baza de date ajunge la utilizator, iar fișierul nefolosit nu rămâne pe disc
	before := files()
	dbDown := errors.New("db down")
	users.upsertProfile = func(*domain.UserProfile) error { return dbDown }
	if _, err := upload("a.png", pngBytes, 10); !errors.Is(err, dbDown) || errors.Is(err, usecase.ErrPhotoInvalid) {
		t.Errorf("eroarea de salvare trebuie propagată: %v", err)
	}
	users.getProfile = func(int64) (*domain.UserProfile, error) { return nil, dbDown }
	users.upsertProfile = func(*domain.UserProfile) error {
		t.Error("profilul necitit nu se suprascrie")
		return nil
	}
	if _, err := upload("a.png", pngBytes, 10); !errors.Is(err, dbDown) {
		t.Errorf("eroarea de citire trebuie propagată: %v", err)
	}
	if files() != before {
		t.Errorf("fișierele nefolosite se șterg: %d, apoi %d", before, files())
	}

	// director imposibil de creat
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc = usecase.NewProfileService(&userRepoMock{}, filepath.Join(blocked, "sub"), "http://api")
	if _, err := upload("a.png", pngBytes, 10); err == nil {
		t.Error("eroarea de creare a directorului trebuie propagată")
	}
}
