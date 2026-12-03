package boxconfig

// envars.yaml: named env entries a session can take whole, such as one per deployment
// of a caller that reaches this box from several places. Its own file, beside cbx.yaml,
// because the API writes it: a write here can never touch the roles. Each entry belongs to
// the key that first wrote it, so one deployment's key cannot repoint another's tools.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"gopkg.in/yaml.v3"
)

// Envars maps an entry's name to the entry.
type Envars map[string]Entry

// Entry is the variables one entry sets, and the label of the key it belongs to.
type Entry struct {
	Owner string            `yaml:"owner"`
	Env   map[string]string `yaml:"env"`
}

// UnmarshalYAML also reads an entry written before entries had owners, a bare map of
// variables: it belongs to no key until one writes it again.
func (e *Entry) UnmarshalYAML(n *yaml.Node) error {
	type owned Entry
	var o owned
	if err := n.Decode(&o); err == nil && o.Env != nil {
		*e = Entry(o)
		return nil
	}
	*e = Entry{}
	return n.Decode(&e.Env)
}

// ErrNotYours is a write to an entry another key owns.
var ErrNotYours = errors.New("this entry belongs to another key")

// DefaultEnvarsPath is where the entries live, beside cbx.yaml.
func DefaultEnvarsPath() string { return filepath.Join(configDir(), "envars.yaml") }

// envarsMu orders the read-modify-write of concurrent PUTs and DELETEs, so two deploys
// writing at once both land.
var envarsMu sync.Mutex

// LoadEnvars reads the entries. An absent file is none; a malformed one is an error
// naming the file, never an empty map, which would refuse every session that names one.
func LoadEnvars(path string) (Envars, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Envars{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	envs := Envars{}
	if err := yaml.Unmarshal(raw, &envs); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return envs, nil
}

// PutEnvar adds or replaces one entry for owner. An entry another key owns is refused with
// ErrNotYours; one with no owner yet becomes owner's. A malformed file is refused rather
// than overwritten, so the entries a person can still read in it are not lost.
func PutEnvar(path, name, owner string, vars map[string]string) error {
	return editEnvars(path, func(envs Envars) (bool, error) {
		if held := envs[name].Owner; held != "" && held != owner {
			return false, ErrNotYours
		}
		envs[name] = Entry{Owner: owner, Env: vars}
		return true, nil
	})
}

// DeleteEnvar removes one of owner's entries, reporting whether owner had it.
func DeleteEnvar(path, name, owner string) (bool, error) {
	var found bool
	err := editEnvars(path, func(envs Envars) (bool, error) {
		entry, ok := envs[name]
		found = ok && entry.Owner == owner
		if found {
			delete(envs, name)
		}
		return found, nil
	})
	return found, err
}

func editEnvars(path string, edit func(Envars) (bool, error)) error {
	envarsMu.Lock()
	defer envarsMu.Unlock()
	envs, err := LoadEnvars(path)
	if err != nil {
		return err
	}
	if changed, err := edit(envs); !changed || err != nil {
		return err
	}
	out, err := yaml.Marshal(envs)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o600)
}
