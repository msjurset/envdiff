package snap

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// DefaultToolTimeout is the per-tool version probe timeout.
const DefaultToolTimeout = 300 * time.Millisecond

// ToolInfo holds the resolved binary path and reported version of a runtime or CLI tool.
type ToolInfo struct {
	Path    string `json:"path"`
	Version string `json:"version"`
}

// Snapshot captures a redacted point-in-time view of a shell environment.
type Snapshot struct {
	Name      string              `json:"name"`
	CreatedAt time.Time           `json:"created_at"`
	CWD       string              `json:"cwd"`
	Shell     string              `json:"shell"`
	OS        string              `json:"os"`
	Arch      string              `json:"arch"`
	Env       map[string]string   `json:"env"`
	Path      []string            `json:"path"`
	Tools     map[string]ToolInfo `json:"tools,omitempty"`
}

// CollectOptions configures snapshot collection.
type CollectOptions struct {
	Name         string
	IncludeTools bool
	ToolTimeout  time.Duration
}

var secretSubstrings = []string{
	"KEY",
	"SECRET",
	"TOKEN",
	"PASS",
	"AUTH",
	"CRED",
	"PRIVATE",
	"COOKIE",
	"SESSION",
	"JWT",
	"BEARER",
	"API",
	"CERT",
	"SALT",
	"SIGN",
}

var ignoredEnvVars = map[string]struct{}{
	"_":      {},
	"SHLVL":  {},
	"OLDPWD": {},
	"PWD":    {},
	"PATH":   {},
}

type toolSpec struct {
	name string
	args []string
}

var defaultTools = []toolSpec{
	{name: "go", args: []string{"version"}},
	{name: "python3", args: []string{"--version"}},
	{name: "node", args: []string{"--version"}},
	{name: "npm", args: []string{"--version"}},
	{name: "ruby", args: []string{"--version"}},
	{name: "java", args: []string{"-version"}},
	{name: "rustc", args: []string{"--version"}},
	{name: "cargo", args: []string{"--version"}},
	{name: "docker", args: []string{"--version"}},
	{name: "kubectl", args: []string{"version", "--client"}},
	{name: "git", args: []string{"--version"}},
	{name: "brew", args: []string{"--version"}},
	{name: "uv", args: []string{"--version"}},
	{name: "gh", args: []string{"--version"}},
}

// IsSecretKey reports whether an environment variable name matches any secret redaction pattern.
func IsSecretKey(name string) bool {
	upper := strings.ToUpper(name)
	for _, sub := range secretSubstrings {
		if strings.Contains(upper, sub) {
			return true
		}
	}
	return false
}

// RedactValue hashes a secret value to a deterministic 8-hex-character redacted placeholder.
func RedactValue(val string) string {
	sum := sha256.Sum256([]byte(val))
	return fmt.Sprintf("<redacted:%x>", sum[:4])
}

// ParseEnviron extracts redacted environment variables and ordered PATH entries
// from a slice of "KEY=VALUE" strings.
func ParseEnviron(environ []string) (map[string]string, []string) {
	env := make(map[string]string, len(environ))
	var rawPath string

	for _, entry := range environ {
		k, v, ok := strings.Cut(entry, "=")
		if !ok || k == "" {
			continue
		}
		if k == "PATH" {
			rawPath = v
			continue
		}
		if _, skip := ignoredEnvVars[k]; skip {
			continue
		}
		if IsSecretKey(k) {
			env[k] = RedactValue(v)
		} else {
			env[k] = v
		}
	}

	var pathEntries []string
	if rawPath != "" {
		pathEntries = filepath.SplitList(rawPath)
	}
	if pathEntries == nil {
		pathEntries = []string{}
	}
	return env, pathEntries
}

// Collect captures the current shell environment, PATH, metadata, and optionally active tool versions.
func Collect(ctx context.Context, opts CollectOptions) *Snapshot {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}
	env, pathEntries := ParseEnviron(os.Environ())

	s := &Snapshot{
		Name:      opts.Name,
		CreatedAt: time.Now().UTC(),
		CWD:       cwd,
		Shell:     os.Getenv("SHELL"),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		Env:       env,
		Path:      pathEntries,
	}

	if opts.IncludeTools {
		timeout := opts.ToolTimeout
		if timeout <= 0 {
			timeout = DefaultToolTimeout
		}
		s.Tools = probeTools(ctx, defaultTools, timeout)
	}

	return s
}

func probeTools(ctx context.Context, specs []toolSpec, timeout time.Duration) map[string]ToolInfo {
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		tools = make(map[string]ToolInfo, len(specs))
	)

	for _, spec := range specs {
		wg.Add(1)
		go func(sp toolSpec) {
			defer wg.Done()
			info, ok := probeTool(ctx, sp, timeout)
			if !ok {
				return
			}
			mu.Lock()
			tools[sp.name] = info
			mu.Unlock()
		}(spec)
	}

	wg.Wait()
	return tools
}

func probeTool(ctx context.Context, spec toolSpec, timeout time.Duration) (ToolInfo, bool) {
	binPath, err := exec.LookPath(spec.name)
	if err != nil {
		return ToolInfo{}, false
	}

	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(tctx, binPath, spec.args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ToolInfo{}, false
	}

	ver := firstNonEmptyLine(string(out))
	if ver == "" {
		return ToolInfo{}, false
	}
	return ToolInfo{
		Path:    binPath,
		Version: ver,
	}, true
}

func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}
