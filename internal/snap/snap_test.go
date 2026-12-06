package snap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestIsSecretKey(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{name: "AWS_ACCESS_KEY_ID", want: true},
		{name: "APP_SECRET", want: true},
		{name: "GITHUB_TOKEN", want: true},
		{name: "DB_PASSWORD", want: true},
		{name: "OAUTH_CLIENT", want: true},
		{name: "GOOGLE_APPLICATION_CREDENTIALS", want: true},
		{name: "SSH_PRIVATE_DATA", want: true},
		{name: "HTTP_COOKIE", want: true},
		{name: "USER_SESSION_ID", want: true},
		{name: "SERVICE_JWT", want: true},
		{name: "HTTP_BEARER", want: true},
		{name: "OPENAI_API_URL", want: true},
		{name: "TLS_CERT_PEM", want: true},
		{name: "HASH_SALT", want: true},
		{name: "WEBHOOK_SIGNING", want: true},
		{name: "my_token_lower", want: true},
		{name: "HOME", want: false},
		{name: "EDITOR", want: false},
		{name: "GOPATH", want: false},
		{name: "LANG", want: false},
		{name: "TERM", want: false},
		{name: "NODE_ENV", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsSecretKey(tc.name); got != tc.want {
				t.Errorf("IsSecretKey(%q) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestParseEnvironRedactionAndFiltering(t *testing.T) {
	secretA := "super-secret-value-alpha-9911"
	secretB := "super-secret-value-beta-2288"

	environA := []string{
		"EDITOR=vim",
		"NODE_ENV=development",
		"API_TOKEN=" + secretA,
		"DB_PASSWORD=" + secretA,
		"_=/usr/bin/env",
		"SHLVL=2",
		"OLDPWD=/tmp/old",
		"PWD=/tmp/cur",
		"PATH=/opt/bin" + string(os.PathListSeparator) + "/usr/bin",
	}
	environB := []string{
		"EDITOR=vim",
		"NODE_ENV=production",
		"API_TOKEN=" + secretB,
		"DB_PASSWORD=" + secretA,
		"PATH=/opt/bin" + string(os.PathListSeparator) + "/usr/bin",
	}

	envA, pathA := ParseEnviron(environA)
	envB, _ := ParseEnviron(environB)

	// Ephemeral vars must be omitted from Env.
	for _, omitted := range []string{"_", "SHLVL", "OLDPWD", "PWD", "PATH"} {
		if _, ok := envA[omitted]; ok {
			t.Errorf("expected ephemeral var %q to be omitted from Env", omitted)
		}
	}

	// PATH must be parsed in order.
	wantPath := []string{"/opt/bin", "/usr/bin"}
	if !reflect.DeepEqual(pathA, wantPath) {
		t.Errorf("pathA = %v, want %v", pathA, wantPath)
	}

	// Plaintext secrets must NEVER appear in Env values.
	for k, v := range envA {
		if strings.Contains(v, secretA) {
			t.Fatalf("plaintext secret leaked in envA[%q] = %q", k, v)
		}
	}
	if !strings.HasPrefix(envA["API_TOKEN"], "<redacted:") || !strings.HasSuffix(envA["API_TOKEN"], ">") {
		t.Fatalf("expected redacted placeholder for API_TOKEN, got %q", envA["API_TOKEN"])
	}
	if len(envA["API_TOKEN"]) != len("<redacted:12345678>") {
		t.Fatalf("expected 8-hex-char redacted hash, got %q", envA["API_TOKEN"])
	}

	// Same secret value produces identical redacted hash; different value produces different hash.
	if envA["DB_PASSWORD"] != envB["DB_PASSWORD"] {
		t.Errorf("identical secret values should have identical hashes: %q vs %q", envA["DB_PASSWORD"], envB["DB_PASSWORD"])
	}
	if envA["API_TOKEN"] == envB["API_TOKEN"] {
		t.Errorf("changed secret values must produce different hashes, both got %q", envA["API_TOKEN"])
	}

	// Diff detects changed secret without leaking plaintext in JSON output.
	diff := Diff(
		&Snapshot{Name: "a", Env: envA, Path: pathA},
		&Snapshot{Name: "b", Env: envB, Path: pathA},
	)
	rawJSON, err := json.Marshal(diff)
	if err != nil {
		t.Fatalf("marshal diff: %v", err)
	}
	jsonStr := string(rawJSON)
	if strings.Contains(jsonStr, secretA) || strings.Contains(jsonStr, secretB) {
		t.Fatalf("plaintext secret leaked into diff JSON: %s", jsonStr)
	}

	foundTokenChange := false
	for _, ch := range diff.Env.Changed {
		if ch.Key == "API_TOKEN" {
			foundTokenChange = true
		}
		if ch.Key == "DB_PASSWORD" {
			t.Errorf("unchanged secret DB_PASSWORD should not appear in Env.Changed")
		}
	}
	if !foundTokenChange {
		t.Errorf("expected API_TOKEN change to be detected in diff.Env.Changed, got %+v", diff.Env.Changed)
	}
}

func TestDiffPath(t *testing.T) {
	tests := []struct {
		name          string
		pathA         []string
		pathB         []string
		wantAdded     []string
		wantRemoved   []string
		wantReordered []PathMove
	}{
		{
			name:  "identical",
			pathA: []string{"/usr/local/bin", "/usr/bin", "/bin"},
			pathB: []string{"/usr/local/bin", "/usr/bin", "/bin"},
		},
		{
			name:      "prepend without false reordering",
			pathA:     []string{"/usr/bin", "/bin"},
			pathB:     []string{"/opt/custom/bin", "/usr/bin", "/bin"},
			wantAdded: []string{"/opt/custom/bin"},
		},
		{
			name:        "removed entry",
			pathA:       []string{"/opt/old/bin", "/usr/bin", "/bin"},
			pathB:       []string{"/usr/bin", "/bin"},
			wantRemoved: []string{"/opt/old/bin"},
		},
		{
			name:  "reordered entries",
			pathA: []string{"/usr/local/bin", "/usr/bin", "/bin"},
			pathB: []string{"/usr/bin", "/usr/local/bin", "/bin"},
			wantReordered: []PathMove{
				{Entry: "/usr/local/bin", FromIndex: 0, ToIndex: 1},
				{Entry: "/usr/bin", FromIndex: 1, ToIndex: 0},
			},
		},
		{
			name:        "added removed and reordered combined",
			pathA:       []string{"/a", "/b", "/c"},
			pathB:       []string{"/d", "/c", "/a"},
			wantAdded:   []string{"/d"},
			wantRemoved: []string{"/b"},
			wantReordered: []PathMove{
				{Entry: "/a", FromIndex: 0, ToIndex: 2},
				{Entry: "/c", FromIndex: 2, ToIndex: 1},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := Diff(
				&Snapshot{Name: "a", Path: tc.pathA},
				&Snapshot{Name: "b", Path: tc.pathB},
			)
			if !reflect.DeepEqual(res.Path.Added, tc.wantAdded) {
				t.Errorf("Added = %v, want %v", res.Path.Added, tc.wantAdded)
			}
			if !reflect.DeepEqual(res.Path.Removed, tc.wantRemoved) {
				t.Errorf("Removed = %v, want %v", res.Path.Removed, tc.wantRemoved)
			}
			if !reflect.DeepEqual(res.Path.Reordered, tc.wantReordered) {
				t.Errorf("Reordered = %+v, want %+v", res.Path.Reordered, tc.wantReordered)
			}
		})
	}
}

func TestDiffToolsAndContext(t *testing.T) {
	a := &Snapshot{
		Name:  "tab-a",
		CWD:   "/workspace/project-a",
		Shell: "/bin/zsh",
		Env:   map[string]string{"FOO": "1", "OLD": "yes"},
		Path:  []string{"/usr/bin"},
		Tools: map[string]ToolInfo{
			"go":      {Path: "/usr/local/go/bin/go", Version: "go version go1.24.0 darwin/arm64"},
			"node":    {Path: "/opt/node20/bin/node", Version: "v20.10.0"},
			"python3": {Path: "/usr/bin/python3", Version: "Python 3.11.0"},
		},
	}
	b := &Snapshot{
		Name:  "tab-b",
		CWD:   "/workspace/project-b",
		Shell: "/bin/bash",
		Env:   map[string]string{"FOO": "2", "NEW": "ok"},
		Path:  []string{"/usr/bin"},
		Tools: map[string]ToolInfo{
			"go":   {Path: "/usr/local/go/bin/go", Version: "go version go1.25.5 darwin/arm64"},
			"node": {Path: "/opt/node20/bin/node", Version: "v20.10.0"},
			"uv":   {Path: "/opt/homebrew/bin/uv", Version: "uv 0.5.0"},
		},
	}

	res := Diff(a, b)
	if !res.HasChanges() {
		t.Fatal("expected HasChanges() to be true")
	}
	if res.CWD == nil || res.CWD.From != a.CWD || res.CWD.To != b.CWD {
		t.Errorf("unexpected CWD diff: %+v", res.CWD)
	}
	if res.Shell == nil || res.Shell.From != a.Shell || res.Shell.To != b.Shell {
		t.Errorf("unexpected Shell diff: %+v", res.Shell)
	}
	if len(res.Tools.Added) != 1 || res.Tools.Added["uv"].Version != "uv 0.5.0" {
		t.Errorf("unexpected Tools.Added: %+v", res.Tools.Added)
	}
	if len(res.Tools.Removed) != 1 || res.Tools.Removed["python3"].Version != "Python 3.11.0" {
		t.Errorf("unexpected Tools.Removed: %+v", res.Tools.Removed)
	}
	if len(res.Tools.Changed) != 1 || res.Tools.Changed[0].Name != "go" {
		t.Errorf("unexpected Tools.Changed: %+v", res.Tools.Changed)
	}
}

func TestStoreLifecycleAndValidation(t *testing.T) {
	dir := t.TempDir()
	st := &Store{Dir: dir}

	invalidNames := []string{"", ".", "..", "../escape", "a/b", "has space", "bad$name"}
	for _, bad := range invalidNames {
		if err := ValidateName(bad); err == nil {
			t.Errorf("ValidateName(%q) expected error, got nil", bad)
		}
	}

	secret := "do-not-write-plaintext-secret"
	env1, path1 := ParseEnviron([]string{"MY_SECRET_KEY=" + secret, "APP=demo", "PATH=/usr/bin"})
	s1 := &Snapshot{
		Name:      "snap-1",
		CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		CWD:       "/workspace/one",
		Shell:     "/bin/zsh",
		OS:        "darwin",
		Arch:      "arm64",
		Env:       env1,
		Path:      path1,
	}
	s2 := &Snapshot{
		Name:      "snap_2.prod",
		CreatedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC),
		CWD:       "/workspace/two",
		Shell:     "/bin/zsh",
		OS:        "darwin",
		Arch:      "arm64",
		Env:       map[string]string{"APP": "demo2"},
		Path:      []string{"/usr/bin"},
	}

	if err := st.Save(s1); err != nil {
		t.Fatalf("Save(s1): %v", err)
	}
	if err := st.Save(s2); err != nil {
		t.Fatalf("Save(s2): %v", err)
	}

	// Verify 0600 permissions and no plaintext secret on disk.
	p1 := filepath.Join(dir, "snap-1.json")
	fi, err := os.Stat(p1)
	if err != nil {
		t.Fatalf("stat snap-1.json: %v", err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Errorf("file permissions = %o, want 0600", perm)
	}
	raw, err := os.ReadFile(p1)
	if err != nil {
		t.Fatalf("read snap-1.json: %v", err)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatalf("plaintext secret leaked to disk in %s", p1)
	}

	// List must return newest first.
	list, err := st.List()
	if err != nil {
		t.Fatalf("List(): %v", err)
	}
	if len(list) != 2 || list[0].Name != "snap_2.prod" || list[1].Name != "snap-1" {
		t.Fatalf("unexpected List() result: %+v", list)
	}

	// Load round-trip.
	loaded, err := st.Load("snap-1")
	if err != nil {
		t.Fatalf("Load(snap-1): %v", err)
	}
	if loaded.CWD != s1.CWD || loaded.Env["MY_SECRET_KEY"] != env1["MY_SECRET_KEY"] {
		t.Errorf("loaded snapshot mismatch: %+v", loaded)
	}

	// Remove.
	if err := st.Remove("snap-1"); err != nil {
		t.Fatalf("Remove(snap-1): %v", err)
	}
	listAfter, err := st.List()
	if err != nil {
		t.Fatalf("List() after remove: %v", err)
	}
	if len(listAfter) != 1 || listAfter[0].Name != "snap_2.prod" {
		t.Fatalf("unexpected List() after remove: %+v", listAfter)
	}
}
