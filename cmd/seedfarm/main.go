// Command seedfarm încarcă ferma simulată (T66) într-o bază Postgres, direct pe DB_HOST:DB_PORT
// (implicit localhost:5432), fără `docker exec`: o instanță veche din alt container nu mai poate
// primi datele în locul bazei pe care o vede API-ul.
//
//	go run ./cmd/seedfarm -db agri_farm -recreate -migrate seeds/test_accounts.sql seeds/farm/ferma.sql
//
// -recreate șterge și creează baza; pe baza principală (DB_NAME din .env) cere și -force.
// -migrate aplică migrațiile cu unealta `migrate` (aceeași ca `make migrate-up`).
// Fișierele rulează în ordine, fiecare într-o tranzacție: la prima eroare comanda se oprește.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/lib/pq"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "seedfarm:", err)
		os.Exit(1)
	}
}

func run() error {
	_ = godotenv.Load()
	dbName := flag.String("db", "agri_farm", "baza în care se încarcă ferma")
	recreate := flag.Bool("recreate", false, "șterge și creează baza înainte de încărcare")
	force := flag.Bool("force", false, "permite -recreate pe baza principală (DB_NAME)")
	migrate := flag.Bool("migrate", false, "aplică migrațiile după creare")
	flag.Parse()

	mainDB := env("DB_NAME", "agri_db")
	if *recreate && *dbName == mainDB && !*force {
		return fmt.Errorf("%s e baza principală (DB_NAME); adaugă -force (make seed-farm FARM_DB=%s FORCE=1) dacă vrei s-o înlocuiești", mainDB, mainDB)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	if *recreate {
		if err := recreateDatabase(ctx, *dbName); err != nil {
			return err
		}
	}
	if *migrate {
		cmd := exec.CommandContext(ctx, "migrate", "-path", "./migrations", "-database", dsn(*dbName), "up")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("migrațiile: %w", err)
		}
	}

	db, err := sql.Open("postgres", dsn(*dbName))
	if err != nil {
		return err
	}
	defer db.Close()
	for _, file := range flag.Args() {
		started := time.Now()
		if err := execFile(ctx, db, file); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		fmt.Printf("%s încărcat în %s (%s)\n", file, *dbName, time.Since(started).Round(time.Millisecond))
	}
	return nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func dsn(database string) string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(env("DB_USER", "agri"), os.Getenv("DB_PASSWORD")),
		Host:     env("DB_HOST", "localhost") + ":" + env("DB_PORT", "5432"),
		Path:     "/" + database,
		RawQuery: "sslmode=" + env("DB_SSLMODE", "disable"),
	}
	return u.String()
}

// recreateDatabase șterge baza (închizând conexiunile rămase, de ex. ale API-ului) și o creează goală.
func recreateDatabase(ctx context.Context, name string) error {
	admin, err := sql.Open("postgres", dsn("postgres"))
	if err != nil {
		return err
	}
	defer admin.Close()
	ident := pq.QuoteIdentifier(name)
	if _, err := admin.ExecContext(ctx, "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)"); err != nil {
		return fmt.Errorf("ștergerea bazei %s: %w", name, err)
	}
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+ident); err != nil {
		return fmt.Errorf("crearea bazei %s: %w", name, err)
	}
	fmt.Printf("baza %s a fost recreată\n", name)
	return nil
}

var explicitTx = regexp.MustCompile(`(?m)^BEGIN;`)

// execFile rulează tot fișierul ca un singur query. Fișierele cu BEGIN/COMMIT proprii rulează pe o
// conexiune dedicată (anulată la eroare); celelalte, într-o tranzacție, ca `psql --single-transaction`.
func execFile(ctx context.Context, db *sql.DB, file string) error {
	content, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	script := string(content)
	if strings.TrimSpace(script) == "" {
		return errors.New("fișier gol")
	}
	if explicitTx.MatchString(script) {
		conn, err := db.Conn(ctx)
		if err != nil {
			return err
		}
		defer conn.Close()
		if _, err := conn.ExecContext(ctx, script); err != nil {
			_, _ = conn.ExecContext(ctx, "ROLLBACK")
			return err
		}
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, script); err != nil {
		return err
	}
	return tx.Commit()
}
