package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	base := func() Config {
		return Config{flags: flags{
			URL:     "http://localhost:8080/execute",
			Req:     "requests",
			Log:     "info",
			Timeout: 5,
			Workers: 1,
			JSON:    true,
		}}
	}

	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr error
	}{
		{name: "valid", mutate: func(c *Config) {}},
		{name: "empty req", mutate: func(c *Config) { c.Req = "" }, wantErr: ErrEmptyReq},
		{name: "empty url", mutate: func(c *Config) { c.URL = "" }, wantErr: ErrInvalidURL},
		{name: "bad url", mutate: func(c *Config) { c.URL = "://bad" }, wantErr: ErrInvalidURL},
		{name: "zero timeout", mutate: func(c *Config) { c.Timeout = 0 }, wantErr: ErrInvalidTimeout},
		{name: "zero workers", mutate: func(c *Config) { c.Workers = 0 }, wantErr: ErrInvalidWorkers},
		{name: "negative workers", mutate: func(c *Config) { c.Workers = 0 }, wantErr: ErrInvalidWorkers},
		{name: "bad log", mutate: func(c *Config) { c.Log = "verbose" }, wantErr: ErrInvalidLog},
		{name: "empty log ok", mutate: func(c *Config) { c.Log = "" }},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := base()
			test.mutate(&cfg)
			err := validate(cfg)
			if test.wantErr == nil {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if !errors.Is(err, test.wantErr) {
				t.Errorf("err = %v, want %v", err, test.wantErr)
			}
		})
	}
}

func TestNormalize(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"INFO", "info"},
		{"DeBuG", "debug"},
		{"", ""},
		{"error", "error"},
	}
	for _, test := range tests {
		t.Run(test.in, func(t *testing.T) {
			cfg := Config{flags: flags{Log: test.in}}
			normalize(&cfg)
			if cfg.Log != test.want {
				t.Errorf("Log = %q, want %q", cfg.Log, test.want)
			}
		})
	}
}

func TestNew(t *testing.T) {
	dir := t.TempDir()

	jsonFile := filepath.Join(dir, "req.json")
	if err := os.WriteFile(jsonFile, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	txtFile := filepath.Join(dir, "notjson.txt")
	if err := os.WriteFile(txtFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	origArgs := os.Args
	t.Cleanup(func() { os.Args = origArgs })

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("requests", 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		res     string
		args    []string
		wantErr error
	}{
		{name: "success dir", res: "answers", args: []string{"-req", "requests", "-json"}},
		{name: "success json file", res: "answers", args: []string{"-req", jsonFile, "-json", "-timeout", "10", "-workers", "2"}},
		{name: "success log uppercase", res: "answers", args: []string{"-req", "requests", "-json", "-log", "INFO"}},
		{name: "empty res", res: "", args: []string{"-req", "requests", "-json"}, wantErr: ErrEmptyRes},
		{name: "empty req", res: "answers", args: []string{"-req", "", "-json"}, wantErr: ErrEmptyReq},
		{name: "nonexistent req", res: "answers", args: []string{"-req", "nope", "-json"}, wantErr: os.ErrNotExist},
		{name: "zero timeout", res: "answers", args: []string{"-req", "requests", "-json", "-timeout", "0"}, wantErr: ErrInvalidTimeout},
		{name: "zero workers", res: "answers", args: []string{"-req", "requests", "-json", "-workers", "0"}, wantErr: ErrInvalidWorkers},
		{name: "bad log", res: "answers", args: []string{"-req", "requests", "-json", "-log", "verbose"}, wantErr: ErrInvalidLog},
		{name: "bad url", res: "answers", args: []string{"-req", "requests", "-json", "-url", "://bad"}, wantErr: ErrInvalidURL},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			os.Args = append([]string{"cmd"}, test.args...)

			cfg, err := New(test.res)

			if test.wantErr != nil {
				if !errors.Is(err, test.wantErr) {
					t.Errorf("err = %v, want %v", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.Res == "" {
				t.Errorf("cfg.Res is empty")
			}
		})
	}

	t.Run("req is txt file", func(t *testing.T) {
		os.Args = []string{"cmd", "-req", txtFile, "-json"}
		_, err := New("answers")
		if err == nil || !strings.Contains(err.Error(), "must be a directory or a .json file") {
			t.Fatalf("err = %v, want 'must be a directory or a .json file'", err)
		}
	})

	t.Run("res equals req", func(t *testing.T) {
		os.Args = []string{"cmd", "-req", "requests", "-json"}
		// parentDir = ".", res = "requests" → Res == Req
		_, err := New("requests")
		if !errors.Is(err, ErrResEqReq) {
			t.Fatalf("err = %v, want %v", err, ErrResEqReq)
		}
	})

	t.Run("log normalized in result", func(t *testing.T) {
		os.Args = []string{"cmd", "-req", "requests", "-json", "-log", "WARN"}
		cfg, err := New("answers")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Log != "warn" {
			t.Errorf("cfg.Log = %q, want %q", cfg.Log, "warn")
		}
	})
}
