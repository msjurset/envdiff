package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/msjurset/envdiff/internal/snap"
)

func TestCLISubcommands(t *testing.T) {
	store := &snap.Store{Dir: t.TempDir()}

	// Seed two snapshots directly for deterministic diffing.
	sA := &snap.Snapshot{
		Name:      "alpha",
		CreatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		CWD:       "/workspace/alpha",
		Shell:     "/bin/zsh",
		OS:        "darwin",
		Arch:      "arm64",
		Env: map[string]string{
			"MODE":      "dev",
			"API_TOKEN": snap.RedactValue("secret-one"),
		},
		Path: []string{"/opt/a/bin", "/usr/bin"},
		Tools: map[string]snap.ToolInfo{
			"go": {Path: "/usr/local/bin/go", Version: "go version go1.24.0"},
		},
	}
	sB := &snap.Snapshot{
		Name:      "beta",
		CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		CWD:       "/workspace/beta",
		Shell:     "/bin/zsh",
		OS:        "darwin",
		Arch:      "arm64",
		Env: map[string]string{
			"MODE":      "prod",
			"API_TOKEN": snap.RedactValue("secret-two"),
			"EXTRA":     "enabled",
		},
		Path: []string{"/usr/bin", "/opt/a/bin", "/opt/b/bin"},
		Tools: map[string]snap.ToolInfo{
			"go": {Path: "/usr/local/bin/go", Version: "go version go1.25.5"},
		},
	}
	if err := store.Save(sA); err != nil {
		t.Fatalf("seed alpha: %v", err)
	}
	if err := store.Save(sB); err != nil {
		t.Fatalf("seed beta: %v", err)
	}

	tests := []struct {
		name         string
		args         []string
		isTTY        bool
		wantCode     int
		wantOutSub   []string
		wantErrSub   []string
		forbidOutSub []string
	}{
		{
			name:       "version flag",
			args:       []string{"-version"},
			wantCode:   0,
			wantOutSub: []string{"envdiff 0.1.0"},
		},
		{
			name:       "help flag",
			args:       []string{"-help"},
			wantCode:   0,
			wantOutSub: []string{"Usage:", "save [name]"},
		},
		{
			name:       "zsh completion",
			args:       []string{"-completion", "zsh"},
			wantCode:   0,
			wantOutSub: []string{"#compdef envdiff", "_arguments -C"},
		},
		{
			name:       "bash completion",
			args:       []string{"-completion", "bash"},
			wantCode:   0,
			wantOutSub: []string{"complete -F _envdiff envdiff"},
		},
		{
			name:       "unsupported completion shell",
			args:       []string{"-completion", "fish"},
			wantCode:   2,
			wantErrSub: []string{"unsupported shell"},
		},
		{
			name:       "unknown flag",
			args:       []string{"-bogus"},
			wantCode:   2,
			wantErrSub: []string{"unknown flag"},
		},
		{
			name:       "list snapshots",
			args:       []string{"list"},
			wantCode:   0,
			wantOutSub: []string{"alpha", "beta", "/workspace/alpha"},
		},
		{
			name:       "show saved snapshot",
			args:       []string{"show", "alpha"},
			wantCode:   0,
			wantOutSub: []string{"Snapshot: alpha", "MODE=dev", "<redacted:"},
		},
		{
			name:         "diff two saved snapshots non-TTY has no ANSI codes",
			args:         []string{"alpha", "beta"},
			isTTY:        false,
			wantCode:     0,
			wantOutSub:   []string{"Diff: alpha -> beta", "+ EXTRA=enabled", "~ MODE: dev -> prod", "~ API_TOKEN:", "+ /opt/b/bin", "~ go:"},
			forbidOutSub: []string{"\033[", "secret-one", "secret-two"},
		},
		{
			name:         "diff two saved snapshots with no-tools omits tools",
			args:         []string{"-no-tools", "alpha", "beta"},
			wantCode:     0,
			wantOutSub:   []string{"Diff: alpha -> beta", "+ EXTRA=enabled"},
			forbidOutSub: []string{"go1.25.5"},
		},
		{
			name:       "diff missing snapshot",
			args:       []string{"missing-snap"},
			wantCode:   1,
			wantErrSub: []string{"not found"},
		},
		{
			name:       "save snapshot without tools",
			args:       []string{"save", "-no-tools", "live-test"},
			wantCode:   0,
			wantOutSub: []string{`Saved snapshot "live-test"`},
		},
		{
			name:       "diff saved against live shell",
			args:       []string{"-no-tools", "live-test"},
			wantCode:   0,
			wantOutSub: []string{"Diff: live-test -> current", "No differences."},
		},
		{
			name:       "remove saved snapshot",
			args:       []string{"rm", "live-test"},
			wantCode:   0,
			wantOutSub: []string{`Removed snapshot "live-test"`},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := run(tc.args, store, &out, &errBuf, tc.isTTY)
			if code != tc.wantCode {
				t.Fatalf("run(%v) code = %d, want %d (stdout=%q stderr=%q)", tc.args, code, tc.wantCode, out.String(), errBuf.String())
			}
			for _, sub := range tc.wantOutSub {
				if !strings.Contains(out.String(), sub) {
					t.Errorf("stdout missing %q:\n%s", sub, out.String())
				}
			}
			for _, sub := range tc.wantErrSub {
				if !strings.Contains(errBuf.String(), sub) {
					t.Errorf("stderr missing %q:\n%s", sub, errBuf.String())
				}
			}
			for _, sub := range tc.forbidOutSub {
				if strings.Contains(out.String(), sub) {
					t.Errorf("stdout unexpectedly contained %q:\n%s", sub, out.String())
				}
			}
		})
	}
}

func TestCLIJSONDiff(t *testing.T) {
	store := &snap.Store{Dir: t.TempDir()}
	s1 := &snap.Snapshot{Name: "one", Env: map[string]string{"A": "1"}, Path: []string{"/bin"}}
	s2 := &snap.Snapshot{Name: "two", Env: map[string]string{"A": "2"}, Path: []string{"/bin"}}
	if err := store.Save(s1); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(s2); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	code := run([]string{"-json", "one", "two"}, store, &out, &errBuf, false)
	if code != 0 {
		t.Fatalf("unexpected exit code %d: %s", code, errBuf.String())
	}

	var res snap.DiffResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal diff json: %v\nraw: %s", err, out.String())
	}
	if res.FromName != "one" || res.ToName != "two" || len(res.Env.Changed) != 1 || res.Env.Changed[0].Key != "A" {
		t.Errorf("unexpected parsed DiffResult: %+v", res)
	}
}

func TestNoColorRespected(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	store := &snap.Store{Dir: t.TempDir()}
	_ = store.Save(&snap.Snapshot{Name: "a", Env: map[string]string{"X": "1"}})
	_ = store.Save(&snap.Snapshot{Name: "b", Env: map[string]string{"X": "2"}})

	var out, errBuf bytes.Buffer
	code := run([]string{"a", "b"}, store, &out, &errBuf, true)
	if code != 0 {
		t.Fatalf("unexpected exit code %d", code)
	}
	if strings.Contains(out.String(), "\033[") {
		t.Errorf("expected NO_COLOR to suppress ANSI codes, got:\n%q", out.String())
	}
}
