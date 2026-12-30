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
		want    Flags
		wantErr bool
	}{
		{
			name: "defaults",
			args: nil,
			want: Flags{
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
			},
			want: Flags{
				URL:     "http://example.com/api",
				req:     "/tmp/reqs",
				Log:     "debug",
				Timeout: 42,
				Workers: 8,
				Valid:   true,
				Indent:  true,
			},
		},
		{
			name: "json format only",
			args: []string{"-json"},
			want: Flags{
				URL:     "http://localhost:8080/execute",
				req:     "requests",
				Timeout: 5,
				Workers: uint64(runtime.NumCPU()),
			},
		},
		{
			name: "zero timeout is parsed (validated later)",
			args: []string{"-timeout", "0"},
			want: Flags{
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
		in   Flags
		want Flags
	}{
		{name: "empty req stays empty", in: Flags{req: ""}, want: Flags{req: ""}},
		{name: "trailing slash stripped", in: Flags{req: "requests/"}, want: Flags{req: "requests"}},
		{name: "dot slash to dot", in: Flags{req: "./"}, want: Flags{req: "."}},
		{name: "dot preserved", in: Flags{req: "."}, want: Flags{req: "."}},
		{name: "nested clean", in: Flags{req: "a/b/../c/"}, want: Flags{req: "a/c"}},
		{name: "log lowercased", in: Flags{Log: "INFO"}, want: Flags{Log: "info"}},
		{name: "log already lowercase", in: Flags{Log: "warn"}, want: Flags{Log: "warn"}},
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
