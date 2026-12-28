package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	base := func() flags {
		return flags{
			URL:     "http://localhost:8080/execute",
			req:     "requests",
			Log:     "info",
			Timeout: 5,
			Workers: 1,
			JSON:    true,
		}
	}

	tests := []struct {
		name    string
		mutate  func(*flags)
		wantErr error
	}{
		{name: "valid", mutate: func(c *flags) {}},
		{name: "empty req", mutate: func(c *flags) { c.req = "" }, wantErr: ErrEmptyReq},
		{name: "empty url", mutate: func(c *flags) { c.URL = "" }, wantErr: ErrInvalidURL},
		{name: "bad url", mutate: func(c *flags) { c.URL = "://bad" }, wantErr: ErrInvalidURL},
		{name: "zero timeout", mutate: func(c *flags) { c.Timeout = 0 }, wantErr: ErrInvalidTimeout},
		{name: "zero workers", mutate: func(c *flags) { c.Workers = 0 }, wantErr: ErrInvalidWorkers},
		{name: "bad log", mutate: func(c *flags) { c.Log = "verbose" }, wantErr: ErrInvalidLog},
		{name: "empty log ok", mutate: func(c *flags) { c.Log = "" }},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			f := base()
			test.mutate(&f)
			err := validate(f)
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

func TestGetFormat(t *testing.T) {
	tests := []struct {
		name string
		in   flags
		want Format
	}{
		{name: "none", in: flags{}, want: FormatNone},
		{name: "json", in: flags{JSON: true}, want: FormatJSON},
		{name: "pb", in: flags{PB: true}, want: FormatPB},
		{name: "jsonl", in: flags{JSONL: true}, want: FormatJSONL},
		{name: "json+pb", in: flags{JSON: true, PB: true}, want: FormatJSON | FormatPB},
		{name: "all", in: flags{JSON: true, PB: true, JSONL: true}, want: FormatJSON | FormatPB | FormatJSONL},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := getFormat(tt.in); got != tt.want {
				t.Errorf("getFormat() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGetDirs(t *testing.T) {
	dir := t.TempDir()

	jsonFile1 := filepath.Join(dir, "a.json")
	jsonFile2 := filepath.Join(dir, "b.JSON")
	txtFile := filepath.Join(dir, "c.txt")
	subDir := filepath.Join(dir, "sub")
	for _, f := range []string{jsonFile1, jsonFile2, txtFile} {
		if err := os.WriteFile(f, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("directory", func(t *testing.T) {
		dirs, err := getDirs(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(dirs) != 2 {
			t.Fatalf("len(dirs) = %d, want 2 (%v)", len(dirs), dirs)
		}
		for _, d := range dirs {
			if !strings.HasSuffix(strings.ToLower(d), ".json") {
				t.Errorf("unexpected non-json file: %s", d)
			}
		}
	})

	t.Run("single json file", func(t *testing.T) {
		dirs, err := getDirs(jsonFile1)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(dirs) != 1 || dirs[0] != jsonFile1 {
			t.Errorf("dirs = %v, want [%s]", dirs, jsonFile1)
		}
	})

	t.Run("non-json file", func(t *testing.T) {
		_, err := getDirs(txtFile)
		if !errors.Is(err, ErrReqType) {
			t.Errorf("err = %v, want %v", err, ErrReqType)
		}
	})

	t.Run("nonexistent", func(t *testing.T) {
		_, err := getDirs(filepath.Join(dir, "nope"))
		if !errors.Is(err, os.ErrNotExist) {
			t.Errorf("err = %v, want %v", err, os.ErrNotExist)
		}
	})

	t.Run("empty directory", func(t *testing.T) {
		emptyDir := filepath.Join(dir, "empty")
		if err := os.Mkdir(emptyDir, 0o755); err != nil {
			t.Fatal(err)
		}
		dirs, err := getDirs(emptyDir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(dirs) != 0 {
			t.Errorf("dirs = %v, want empty", dirs)
		}
	})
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
		name     string
		res      string
		args     []string
		wantErr  error
		wantDirs int // >0 — проверяем длину Dirs
		wantFmt  Format
	}{
		{
			name:     "success dir",
			res:      "answers",
			args:     []string{"-req", "requests", "-json"},
			wantDirs: 0, // в requests нет json-файлов
			wantFmt:  FormatJSON,
		},
		{
			name:     "success json file",
			res:      "answers",
			args:     []string{"-req", jsonFile, "-json", "-pb", "-timeout", "10", "-workers", "2"},
			wantDirs: 1,
			wantFmt:  FormatJSON | FormatPB,
		},
		{
			name:     "no format",
			res:      "answers",
			args:     []string{"-req", "requests"},
			wantDirs: 0,
			wantFmt:  FormatNone,
		},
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
			if cfg.Format != test.wantFmt {
				t.Errorf("cfg.Format = %v, want %v", cfg.Format, test.wantFmt)
			}
			if len(cfg.Dirs) != test.wantDirs {
				t.Errorf("len(cfg.Dirs) = %d, want %d (%v)", len(cfg.Dirs), test.wantDirs, cfg.Dirs)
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

	t.Run("dirs contain json files", func(t *testing.T) {
		reqDir := filepath.Join(dir, "batch")
		if err := os.Mkdir(reqDir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"a.json", "b.json", "c.txt"} {
			if err := os.WriteFile(filepath.Join(reqDir, name), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		os.Args = []string{"cmd", "-req", reqDir, "-json"}
		cfg, err := New("answers")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(cfg.Dirs) != 2 {
			t.Errorf("len(cfg.Dirs) = %d, want 2 (%v)", len(cfg.Dirs), cfg.Dirs)
		}
	})

	t.Run("req with trailing slash", func(t *testing.T) {
		os.Args = []string{"cmd", "-req", "requests/", "-json"}
		cfg, err := New("answers")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		// Без Clean: parentDir = "requests", resDir = "requests/answers" — ошибка.
		// С Clean:  req = "requests", parentDir = ".", resDir = "answers" — верно.
		if cfg.Res != "answers" {
			t.Errorf("cfg.Res = %q, want %q", cfg.Res, "answers")
		}
	})
}
