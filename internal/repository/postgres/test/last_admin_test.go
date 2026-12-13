package postgres_test

import (
	"errors"
	"sync"
	"testing"

	"agri-api/internal/domain"
	"agri-api/internal/repository"
	"agri-api/internal/repository/postgres"
)

// T131: rămâne mereu cel puțin un administrator care se poate conecta, oricare ar fi calea.
func TestUsers_LastAdminIsKept(t *testing.T) {
	db := requireDB(t)
	repo := postgres.NewUserRepo(db)
	role := func(code string) int64 { return insertID(t, db, `SELECT id FROM roles WHERE code = $1`, code) }
	admin, viewer := role("admin"), role("viewer")
	if _, err := db.Exec(`UPDATE users SET deleted_at = NOW() WHERE role_id = $1`, admin); err != nil {
		t.Fatal(err)
	}
	user := func(email string, roleID int64, confirmed bool) int64 {
		return insertID(t, db, `INSERT INTO users (email, password_hash, role_id, email_confirmed) VALUES ($1, 'x', $2, $3) RETURNING id`,
			email, roleID, confirmed)
	}
	admins := func() int {
		t.Helper()
		count, err := repo.CountByRole("admin")
		if err != nil {
			t.Fatal(err)
		}
		return count
	}

	ana := user("ana-admin@x.ro", admin, true)
	other := user("vasile@x.ro", viewer, true)
	// nu s-ar putea conecta, deci nu ține loc de administrator
	unconfirmed := user("neconfirmat@x.ro", admin, false)

	refused := map[string]func() error{
		"dezactivare":        func() error { return repo.Disable(ana) },
		"ștergere":           func() error { return repo.Delete(ana) },
		"schimbarea rolului": func() error { return repo.UpdateRole(ana, viewer) },
		"editarea rolului": func() error {
			return repo.Update(&domain.User{ID: ana, Email: "ana-admin@x.ro", RoleID: viewer, EmailConfirmed: true})
		},
		"e-mail neconfirmat": func() error {
			return repo.Update(&domain.User{ID: ana, Email: "ana-admin@x.ro", RoleID: admin})
		},
	}
	for name, change := range refused {
		if err := change(); !errors.Is(err, repository.ErrLastAdmin) {
			t.Errorf("%s la ultimul administrator: %v", name, err)
		}
	}
	if saved, err := repo.GetByID(ana); err != nil || saved == nil || saved.RoleID != admin || !saved.EmailConfirmed {
		t.Fatalf("contul trebuia să rămână neatins: %v %+v", err, saved)
	}

	// restul modificărilor merg: e-mailul lui, alt cont, administratorul neconfirmat
	if err := repo.Update(&domain.User{ID: ana, Email: "ana2@x.ro", RoleID: admin, EmailConfirmed: true}); err != nil {
		t.Errorf("schimbarea e-mailului: %v", err)
	}
	if err := repo.Disable(unconfirmed); err != nil {
		t.Errorf("administratorul neconfirmat: %v", err)
	}
	if err := repo.Disable(other); err != nil {
		t.Errorf("alt cont: %v", err)
	}
	if err := repo.Enable(other); err != nil {
		t.Fatal(err)
	}

	// cu un al doilea administrator, primul poate pleca; apoi al doilea rămâne
	if err := repo.UpdateRole(other, admin); err != nil {
		t.Fatal(err)
	}
	if err := repo.Disable(ana); err != nil {
		t.Errorf("mai există un administrator: %v", err)
	}
	if err := repo.Disable(other); !errors.Is(err, repository.ErrLastAdmin) {
		t.Errorf("al doilea a rămas ultimul: %v", err)
	}

	// doi administratori se dezactivează reciproc în aceeași clipă: rămâne unul
	for i := 0; i < 20; i++ {
		if err := repo.Enable(ana); err != nil {
			t.Fatal(err)
		}
		if err := repo.Enable(other); err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		for _, id := range []int64{ana, other} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if err := repo.Disable(id); err != nil && !errors.Is(err, repository.ErrLastAdmin) {
					t.Errorf("dezactivare simultană: %v", err)
				}
			}()
		}
		close(start)
		wg.Wait()
		if got := admins(); got != 1 {
			t.Fatalf("încercarea %d: %d administratori activi, vreau 1", i, got)
		}
	}
}
