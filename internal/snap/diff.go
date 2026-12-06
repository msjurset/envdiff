package snap

import "sort"

// ValueChange represents a change from one string value to another.
type ValueChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// EnvChange represents a modified environment variable.
type EnvChange struct {
	Key  string `json:"key"`
	From string `json:"from"`
	To   string `json:"to"`
}

// EnvDiff summarizes differences in environment variables.
type EnvDiff struct {
	Added   map[string]string `json:"added,omitempty"`
	Removed map[string]string `json:"removed,omitempty"`
	Changed []EnvChange       `json:"changed,omitempty"`
}

// PathMove represents a PATH entry whose relative ordering changed.
type PathMove struct {
	Entry     string `json:"entry"`
	FromIndex int    `json:"from_index"`
	ToIndex   int    `json:"to_index"`
}

// PathDiff summarizes differences in $PATH entries and ordering.
type PathDiff struct {
	Added     []string   `json:"added,omitempty"`
	Removed   []string   `json:"removed,omitempty"`
	Reordered []PathMove `json:"reordered,omitempty"`
}

// ToolChange represents a runtime or CLI tool whose version or path changed.
type ToolChange struct {
	Name string   `json:"name"`
	From ToolInfo `json:"from"`
	To   ToolInfo `json:"to"`
}

// ToolDiff summarizes differences in detected runtime and tool versions.
type ToolDiff struct {
	Added   map[string]ToolInfo `json:"added,omitempty"`
	Removed map[string]ToolInfo `json:"removed,omitempty"`
	Changed []ToolChange        `json:"changed,omitempty"`
}

// DiffResult holds the complete structured diff between two snapshots.
type DiffResult struct {
	FromName string       `json:"from_name"`
	ToName   string       `json:"to_name"`
	CWD      *ValueChange `json:"cwd,omitempty"`
	Shell    *ValueChange `json:"shell,omitempty"`
	Env      EnvDiff      `json:"env"`
	Path     PathDiff     `json:"path"`
	Tools    ToolDiff     `json:"tools"`
}

// HasChanges reports whether any field differed between the two snapshots.
func (d *DiffResult) HasChanges() bool {
	if d.CWD != nil || d.Shell != nil {
		return true
	}
	if len(d.Env.Added) > 0 || len(d.Env.Removed) > 0 || len(d.Env.Changed) > 0 {
		return true
	}
	if len(d.Path.Added) > 0 || len(d.Path.Removed) > 0 || len(d.Path.Reordered) > 0 {
		return true
	}
	if len(d.Tools.Added) > 0 || len(d.Tools.Removed) > 0 || len(d.Tools.Changed) > 0 {
		return true
	}
	return false
}

// Diff compares snapshot a (baseline) against snapshot b (target).
func Diff(a, b *Snapshot) *DiffResult {
	res := &DiffResult{
		FromName: a.Name,
		ToName:   b.Name,
	}

	if a.CWD != b.CWD {
		res.CWD = &ValueChange{From: a.CWD, To: b.CWD}
	}
	if a.Shell != b.Shell {
		res.Shell = &ValueChange{From: a.Shell, To: b.Shell}
	}

	res.Env = diffEnv(a.Env, b.Env)
	res.Path = diffPath(a.Path, b.Path)
	res.Tools = diffTools(a.Tools, b.Tools)

	return res
}

func diffEnv(a, b map[string]string) EnvDiff {
	var d EnvDiff

	for k, bv := range b {
		av, ok := a[k]
		if !ok {
			if d.Added == nil {
				d.Added = make(map[string]string)
			}
			d.Added[k] = bv
		} else if av != bv {
			d.Changed = append(d.Changed, EnvChange{Key: k, From: av, To: bv})
		}
	}

	for k, av := range a {
		if _, ok := b[k]; !ok {
			if d.Removed == nil {
				d.Removed = make(map[string]string)
			}
			d.Removed[k] = av
		}
	}

	sort.Slice(d.Changed, func(i, j int) bool {
		return d.Changed[i].Key < d.Changed[j].Key
	})
	return d
}

func diffPath(a, b []string) PathDiff {
	var d PathDiff

	inA := make(map[string]int, len(a))
	for i, p := range a {
		if _, exists := inA[p]; !exists {
			inA[p] = i
		}
	}
	inB := make(map[string]int, len(b))
	for i, p := range b {
		if _, exists := inB[p]; !exists {
			inB[p] = i
		}
	}

	seenAdded := make(map[string]struct{})
	for _, p := range b {
		if _, ok := inA[p]; !ok {
			if _, dup := seenAdded[p]; !dup {
				d.Added = append(d.Added, p)
				seenAdded[p] = struct{}{}
			}
		}
	}

	seenRemoved := make(map[string]struct{})
	for _, p := range a {
		if _, ok := inB[p]; !ok {
			if _, dup := seenRemoved[p]; !dup {
				d.Removed = append(d.Removed, p)
				seenRemoved[p] = struct{}{}
			}
		}
	}

	// Compare relative ordering among common entries (first occurrence of each)
	// so prepending a single new entry does not flag every existing entry as reordered.
	commonA := make([]string, 0, len(a))
	seenCommonA := make(map[string]struct{})
	for _, p := range a {
		if _, ok := inB[p]; ok {
			if _, dup := seenCommonA[p]; !dup {
				commonA = append(commonA, p)
				seenCommonA[p] = struct{}{}
			}
		}
	}

	commonBPos := make(map[string]int, len(commonA))
	idx := 0
	for _, p := range b {
		if _, ok := inA[p]; ok {
			if _, dup := commonBPos[p]; !dup {
				commonBPos[p] = idx
				idx++
			}
		}
	}

	for posA, p := range commonA {
		if commonBPos[p] != posA {
			d.Reordered = append(d.Reordered, PathMove{
				Entry:     p,
				FromIndex: inA[p],
				ToIndex:   inB[p],
			})
		}
	}

	return d
}

func diffTools(a, b map[string]ToolInfo) ToolDiff {
	var d ToolDiff

	for name, bt := range b {
		at, ok := a[name]
		if !ok {
			if d.Added == nil {
				d.Added = make(map[string]ToolInfo)
			}
			d.Added[name] = bt
		} else if at.Path != bt.Path || at.Version != bt.Version {
			d.Changed = append(d.Changed, ToolChange{Name: name, From: at, To: bt})
		}
	}

	for name, at := range a {
		if _, ok := b[name]; !ok {
			if d.Removed == nil {
				d.Removed = make(map[string]ToolInfo)
			}
			d.Removed[name] = at
		}
	}

	sort.Slice(d.Changed, func(i, j int) bool {
		return d.Changed[i].Name < d.Changed[j].Name
	})
	return d
}
