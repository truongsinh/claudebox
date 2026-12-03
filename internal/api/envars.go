package api

// The box's env map over HTTP: an entry belongs to the key that first wrote it, and only
// that key lists, rewrites, deletes or takes it, so one deployment's key can neither repoint
// another's tools nor start sessions with them. A session takes an entry whole with
// env_from, subject to its role's session_env as its own env is. Read back by names only,
// as a session's env is.

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/vutran1710/claudebox/internal/boxconfig"
)

type envarsView struct {
	Path string              `json:"path"`
	Envs map[string][]string `json:"envs"`
}

func (s *Server) getEnvars(w http.ResponseWriter, r *http.Request) {
	envs, err := boxconfig.LoadEnvars(s.EnvarsPath)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	names := map[string][]string{}
	for entry, e := range envs {
		if e.Owner == caller(r).Label {
			names[entry] = slices.Sorted(maps.Keys(e.Env))
		}
	}
	writeJSON(w, http.StatusOK, envarsView{Path: s.EnvarsPath, Envs: names})
}

func (s *Server) putEnvar(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !sessionName.MatchString(name) {
		fail(w, http.StatusBadRequest, "an entry name must be 1-64 characters of letters, digits, dot, dash or underscore")
		return
	}
	var vars map[string]string
	if err := decode(r, &vars); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(vars) == 0 {
		fail(w, http.StatusBadRequest, "an entry sets at least one variable")
		return
	}
	for v, value := range vars {
		if !envName.MatchString(v) || strings.ContainsAny(value, "\x00\n\r") {
			fail(w, http.StatusBadRequest, fmt.Sprintf(
				"%q is not an upper-case variable name, or its value holds a newline or NUL", v))
			return
		}
	}
	err := boxconfig.PutEnvar(s.EnvarsPath, name, caller(r).Label, vars)
	if errors.Is(err, boxconfig.ErrNotYours) {
		fail(w, http.StatusForbidden, fmt.Sprintf("entry %q: %v", name, err))
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "env": slices.Sorted(maps.Keys(vars))})
}

func (s *Server) deleteEnvar(w http.ResponseWriter, r *http.Request) {
	found, err := boxconfig.DeleteEnvar(s.EnvarsPath, r.PathValue("name"), caller(r).Label)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !found {
		fail(w, http.StatusNotFound, fmt.Sprintf("no entry %q", r.PathValue("name")))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
