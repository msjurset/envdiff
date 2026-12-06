package snap

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var validNameRe = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

// Store manages persisted snapshots on disk.
type Store struct {
	Dir string
}

// DefaultStore returns a Store backed by os.UserCacheDir()/envdiff.
func DefaultStore() (*Store, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return nil, fmt.Errorf("resolve user cache dir: %w", err)
	}
	return &Store{Dir: filepath.Join(cacheDir, "envdiff")}, nil
}

// ValidateName ensures a snapshot name contains only safe characters.
func ValidateName(name string) error {
	if name == "" {
		return errors.New("snapshot name cannot be empty")
	}
	if name == "." || name == ".." || !validNameRe.MatchString(name) {
		return fmt.Errorf("invalid snapshot name %q: must match [a-zA-Z0-9._-]+", name)
	}
	return nil
}

func (st *Store) pathFor(name string) (string, error) {
	if err := ValidateName(name); err != nil {
		return "", err
	}
	return filepath.Join(st.Dir, name+".json"), nil
}

// Save writes a snapshot to disk with 0600 permissions.
func (st *Store) Save(s *Snapshot) error {
	if s == nil {
		return errors.New("snapshot is nil")
	}
	target, err := st.pathFor(s.Name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(st.Dir, 0o700); err != nil {
		return fmt.Errorf("create snapshot dir: %w", err)
	}

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal snapshot: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(st.Dir, ".envdiff-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp snapshot file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod snapshot file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write snapshot file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close snapshot file: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return fmt.Errorf("commit snapshot file: %w", err)
	}
	cleanup = false
	return nil
}

// Load reads a saved snapshot by name.
func (st *Store) Load(name string) (*Snapshot, error) {
	target, err := st.pathFor(name)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	var s Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("parse snapshot %q: %w", name, err)
	}
	if s.Env == nil {
		s.Env = map[string]string{}
	}
	if s.Path == nil {
		s.Path = []string{}
	}
	return &s, nil
}

// List returns all saved snapshots sorted by CreatedAt descending.
func (st *Store) List() ([]*Snapshot, error) {
	entries, err := os.ReadDir(st.Dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []*Snapshot{}, nil
		}
		return nil, fmt.Errorf("read snapshot dir: %w", err)
	}

	var snaps []*Snapshot
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".json")
		if err := ValidateName(name); err != nil {
			continue
		}
		s, err := st.Load(name)
		if err != nil {
			continue
		}
		snaps = append(snaps, s)
	}

	sort.Slice(snaps, func(i, j int) bool {
		if !snaps[i].CreatedAt.Equal(snaps[j].CreatedAt) {
			return snaps[i].CreatedAt.After(snaps[j].CreatedAt)
		}
		return snaps[i].Name < snaps[j].Name
	})
	return snaps, nil
}

// Remove deletes a saved snapshot by name.
func (st *Store) Remove(name string) error {
	target, err := st.pathFor(name)
	if err != nil {
		return err
	}
	return os.Remove(target)
}
