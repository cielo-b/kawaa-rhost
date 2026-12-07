package config

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDBURLEscapesCredentials(t *testing.T) {
	d := DB{Host: "localhost", Port: "5432", Name: "kawaa_db", SSLMode: "disable",
		User: "kawaa_app", Password: "p@ss:w/rd#?&", MigrateUser: "postgres", MigratePassword: "owner-secret"}

	u, err := url.Parse(d.AppURL())
	if err != nil {
		t.Fatal(err)
	}
	pw, _ := u.User.Password()
	if u.User.Username() != "kawaa_app" || pw != "p@ss:w/rd#?&" {
		t.Fatalf("credentials not round-tripped: %q / %q", u.User.Username(), pw)
	}
	if u.Host != "localhost:5432" || u.Path != "/kawaa_db" || u.Query().Get("sslmode") != "disable" {
		t.Fatalf("unexpected url: %s", u)
	}
	if m, _ := url.Parse(d.MigrateURL()); m.User.Username() != "postgres" {
		t.Fatalf("migrate url should use the owner: %s", m)
	}
}

func TestUpdateDotEnvKeepsTheRestOfTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	original := "# my settings\nKAWAA_ENV=development\nKAWAA_MAX_FAILED_LOGINS=5\n\nKAWAA_DB_PASSWORD=s3cret=with=equals\n"
	if err := os.WriteFile(path, []byte(original), 0o640); err != nil {
		t.Fatal(err)
	}
	err := UpdateDotEnv(path, map[string]string{"KAWAA_MAX_FAILED_LOGINS": "3", "KAWAA_LOCKOUT_MINUTES": "20"})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	want := "# my settings\nKAWAA_ENV=development\nKAWAA_MAX_FAILED_LOGINS=3\n\nKAWAA_DB_PASSWORD=s3cret=with=equals\nKAWAA_LOCKOUT_MINUTES=20\n"
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o640 {
		t.Fatalf("permissions are kept: %v", st.Mode())
	}
	if os.Getenv("KAWAA_LOCKOUT_MINUTES") != "20" {
		t.Fatal("the running process sees it too")
	}
	if ents, _ := os.ReadDir(filepath.Dir(path)); len(ents) != 1 {
		t.Fatalf("no temporary file is left behind: %v", ents)
	}
}

func TestSecurityValidate(t *testing.T) {
	if err := (Security{IdleTimeoutMinutes: 30, MaxFailedLogins: 5, LockoutMinutes: 15}).Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (Security{IdleTimeoutMinutes: 0, MaxFailedLogins: 0, LockoutMinutes: 1}).Validate(); err != nil {
		t.Fatalf("zero turns them off: %v", err)
	}
	bad := Security{IdleTimeoutMinutes: 2, MaxFailedLogins: 1, LockoutMinutes: 0}
	if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), "idle_timeout_minutes") {
		t.Fatalf("out of range is refused: %v", err)
	}
}
