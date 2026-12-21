package config

import (
	"errors"
	"strings"
	"testing"
	"time"
)

type applicationConfig struct {
	Port    int           `env:"APP_TEST_PORT" default:"8080"`
	Debug   bool          `env:"APP_TEST_DEBUG" default:"false"`
	Timeout time.Duration `env:"APP_TEST_TIMEOUT" default:"5s"`
	DBURL   string        `env:"APP_TEST_DATABASE_URL" required:"true"`
}

func (c *applicationConfig) Validate() error {
	if c.Port < 1 || c.Port > 65535 {
		return errors.New("invalid port")
	}
	return nil
}

func TestLoad(t *testing.T) {
	t.Setenv("APP_TEST_DATABASE_URL", "postgres://db")
	got, err := Load[applicationConfig]()
	if err != nil {
		t.Fatal(err)
	}
	if got.Port != 8080 || got.Debug || got.Timeout != 5*time.Second || got.DBURL != "postgres://db" {
		t.Fatalf("unexpected config: %+v", got)
	}

	t.Setenv("APP_TEST_PORT", "70000")
	_, err = Load[applicationConfig]()
	if err == nil || !strings.Contains(err.Error(), "invalid port") {
		t.Fatalf("validation: %v", err)
	}
}

func TestLoadInvalidInput(t *testing.T) {
	type simple struct {
		Port int `env:"APP_TEST_INT"`
	}
	t.Setenv("APP_TEST_INT", "oops")
	if _, err := Load[simple](); err == nil {
		t.Fatal("expected parse error")
	}
	if _, err := Load[int](); err == nil {
		t.Fatal("expected wrong type error")
	}
}

func TestLoadRequired(t *testing.T) {
	type required struct {
		URL string `env:"APP_TEST_REQUIRED" required:"true"`
	}
	t.Setenv("APP_TEST_REQUIRED", "")
	if _, err := Load[required](); err == nil {
		t.Fatal("expected missing required")
	}
}

func TestLoadEmptyUsesDefault(t *testing.T) {
	t.Setenv("APP_TEST_DATABASE_URL", "postgres://db")
	t.Setenv("APP_TEST_PORT", "")
	got, err := Load[applicationConfig]()
	if err != nil || got.Port != 8080 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestLoadReportsAllErrorsWithoutValues(t *testing.T) {
	type secrets struct {
		Int      int           `env:"APP_TEST_S_INT"`
		Uint     uint          `env:"APP_TEST_S_UINT"`
		Bool     bool          `env:"APP_TEST_S_BOOL"`
		Float    float64       `env:"APP_TEST_S_FLOAT"`
		Duration time.Duration `env:"APP_TEST_S_DURATION"`
		Text     time.Time     `env:"APP_TEST_S_TEXT"`
	}
	names := []string{"INT", "UINT", "BOOL", "FLOAT", "DURATION", "TEXT"}
	for _, name := range names {
		t.Setenv("APP_TEST_S_"+name, "s3cr3t")
	}
	_, err := Load[secrets]()
	if err == nil {
		t.Fatal("expected errors")
	}
	if strings.Contains(err.Error(), "s3cr3t") {
		t.Fatalf("value leaked: %v", err)
	}
	for _, name := range names {
		if !strings.Contains(err.Error(), "APP_TEST_S_"+name) {
			t.Errorf("%s not reported in: %v", name, err)
		}
	}
}
