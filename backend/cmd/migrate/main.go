// Command migrate manages the database schema and bootstraps the first platform admin.
//
//	migrate up                      apply all pending migrations
//	migrate down [N]                roll back N migrations (default 1)
//	migrate version                 print the current schema version
//	migrate create-platform-admin -email a@b.c -name "Full Name" -password '...'
//
// It connects as KAWAA_DB_MIGRATE_USER (the schema owner), never the API role.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"

	"github.com/golang-migrate/migrate/v4"

	"kawaa/internal/modules/identity"
	"kawaa/internal/platform/config"
	"kawaa/internal/platform/db"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if err := config.LoadDotEnv(".env"); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.ValidateMigrate(); err != nil {
		return err
	}
	ownerURL := cfg.DB.MigrateURL()
	if len(args) == 0 {
		return errors.New("usage: migrate up | down [N] | version | create-platform-admin -email ... -name ... -password ...")
	}

	switch args[0] {
	case "up", "down", "version":
		m, err := db.NewMigrator(ownerURL)
		if err != nil {
			return err
		}
		defer m.Close()
		return migrateCmd(m, args)
	case "create-platform-admin":
		return createAdmin(ownerURL, args[1:])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func migrateCmd(m *migrate.Migrate, args []string) error {
	switch args[0] {
	case "up":
		if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
			return err
		}
	case "down":
		n := 1
		if len(args) > 1 {
			var err error
			if n, err = strconv.Atoi(args[1]); err != nil || n < 1 {
				return errors.New("down expects a positive number of steps")
			}
		}
		if err := m.Steps(-n); err != nil {
			return err
		}
	}
	v, dirty, err := m.Version()
	if errors.Is(err, migrate.ErrNilVersion) {
		fmt.Println("schema version: none")
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Printf("schema version: %d (dirty=%v)\n", v, dirty)
	return nil
}

func createAdmin(url string, args []string) error {
	fs := flag.NewFlagSet("create-platform-admin", flag.ContinueOnError)
	email := fs.String("email", "", "email address")
	phone := fs.String("phone", "", "phone number")
	name := fs.String("name", "", "full name")
	password := fs.String("password", "", "password (min 12 characters)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	id, err := identity.CreatePlatformAdmin(ctx, pool, *email, *phone, *name, *password)
	if err != nil {
		return err
	}
	fmt.Println("platform admin ready:", id)
	return nil
}
