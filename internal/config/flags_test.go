package config

import (
	"runtime"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		want    flags
		wantErr bool
	}{
		{
			name: "defaults",
			args: nil,
			want: flags{
				URL:     "http://localhost:8080/execute",
				req:     "requests",
				Log:     "",
				Timeout: 5,
				Workers: uint64(runtime.NumCPU()),
			},
		},
		{
			name: "all flags",
			args: []string{
				"-url", "http://example.com/api",
				"-req", "/tmp/reqs",
				"-log", "debug",
				"-timeout", "42",
				"-workers", "8",
				"-valid",
				"-indent",
				"-json",
				"-pb",
				"-jsonl",
			},
			want: flags{
				URL:     "http://example.com/api",
				req:     "/tmp/reqs",
				Log:     "debug",
				Timeout: 42,
				Workers: 8,
				Valid:   true,
				Indent:  true,
				JSON:    true,
				PB:      true,
				JSONL:   true,
			},
		},
		{
			name: "json format only",
			args: []string{"-json"},
			want: flags{
				URL:     "http://localhost:8080/execute",
				req:     "requests",
				Timeout: 5,
				Workers: uint64(runtime.NumCPU()),
				JSON:    true,
			},
		},
		{
			name: "zero timeout is parsed (validated later)",
			args: []string{"-timeout", "0"},
			want: flags{
				URL:     "http://localhost:8080/execute",
				req:     "requests",
				Timeout: 0,
				Workers: uint64(runtime.NumCPU()),
			},
		},
		{
			name:    "unknown flag",
			args:    []string{"-nope"},
			wantErr: true,
		},
		{
			name:    "bad timeout (negative)",
			args:    []string{"-timeout", "-1"},
			wantErr: true,
		},
		{
			name:    "bad workers (negative)",
			args:    []string{"-workers", "-2"},
			wantErr: true,
		},
		{
			name:    "bad timeout (not a number)",
			args:    []string{"-timeout", "abc"},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parse(test.args)

			if test.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got != test.want {
				t.Errorf("got  = %+v\nwant = %+v", got, test.want)
			}
		})
	}
}

func TestParse_ErrorWrapped(t *testing.T) {
	_, err := parse([]string{"-nope"})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.HasPrefix(err.Error(), "parse flags:") {
		t.Errorf("err = %q, want prefix %q", err.Error(), "parse flags:")
	}
}

func TestNormalize(t *testing.T) {
	tests := []struct {
		name string
		in   flags
		want flags
	}{
		{name: "empty req stays empty", in: flags{req: ""}, want: flags{req: ""}},
		{name: "trailing slash stripped", in: flags{req: "requests/"}, want: flags{req: "requests"}},
		{name: "dot slash to dot", in: flags{req: "./"}, want: flags{req: "."}},
		{name: "dot preserved", in: flags{req: "."}, want: flags{req: "."}},
		{name: "nested clean", in: flags{req: "a/b/../c/"}, want: flags{req: "a/c"}},
		{name: "log lowercased", in: flags{Log: "INFO"}, want: flags{Log: "info"}},
		{name: "log already lowercase", in: flags{Log: "warn"}, want: flags{Log: "warn"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.in
			normalize(&got)
			if got != tt.want {
				t.Errorf("normalize() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
