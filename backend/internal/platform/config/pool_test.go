package config

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPoolSettingsReachTheDriver(t *testing.T) {
	t.Setenv("KAWAA_DB_MAX_CONNS", "20")
	t.Setenv("KAWAA_DB_MIN_CONNS", "2")
	t.Setenv("KAWAA_DB_MAX_CONN_LIFETIME", "45m")
	t.Setenv("KAWAA_DB_MAX_CONN_IDLE_TIME", "5m")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	p, err := pgxpool.ParseConfig(c.DB.AppURL())
	if err != nil {
		t.Fatal(err)
	}
	if p.MaxConns != 20 || p.MinConns != 2 || p.MaxConnLifetime != 45*time.Minute || p.MaxConnIdleTime != 5*time.Minute {
		t.Fatalf("pool: max %d min %d lifetime %s idle %s", p.MaxConns, p.MinConns, p.MaxConnLifetime, p.MaxConnIdleTime)
	}
}

func TestPoolSettingsThatMakeNoSenseAreRefused(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"negative maximum":      {"KAWAA_DB_MAX_CONNS": "-1"},
		"minimum above maximum": {"KAWAA_DB_MAX_CONNS": "3", "KAWAA_DB_MIN_CONNS": "4"},
		"not a number":          {"KAWAA_DB_MAX_CONNS": "many"},
		"not a duration":        {"KAWAA_DB_MAX_CONN_LIFETIME": "60"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, k := range []string{"KAWAA_DB_MAX_CONNS", "KAWAA_DB_MIN_CONNS", "KAWAA_DB_MAX_CONN_LIFETIME", "KAWAA_DB_MAX_CONN_IDLE_TIME"} {
				t.Setenv(k, env[k])
			}
			if _, err := Load(); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}
