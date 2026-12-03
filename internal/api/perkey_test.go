package api

// Several deployments of one caller share a box, each with its own key. What one key
// creates, an env entry or a session, belongs to it: another key can neither read nor
// change it, so one deployment cannot repoint or read another's.

import (
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/vutran1710/claudebox/internal/store"
)

func TestAnEntryBelongsToTheKeyThatWroteIt(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		body   any
		status int
	}{
		{"another key cannot rewrite it", "PUT", "/envs/prod", map[string]string{"API_URL": "https://elsewhere.example.com"}, http.StatusForbidden},
		{"another key cannot delete it", "DELETE", "/envs/prod", nil, http.StatusNotFound},
		{"another key does not see it listed", "GET", "/envs", nil, http.StatusOK},
		{"another key cannot start a session from it", "POST", "/sessions", map[string]any{"name": "taken", "env_from": "prod"}, http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			h := answering(t, answers("", "ok"))
			h.do("PUT", "/envs/prod", map[string]string{"API_URL": "https://api.example.com"})
			before, _ := os.ReadFile(h.EnvarsPath)

			w := h.doAs(otherKey, c.method, c.path, c.body)

			if w.Code != c.status || strings.Contains(w.Body.String(), "prod\":") {
				t.Errorf("got %d %s, want %d and nothing of prod", w.Code, w.Body, c.status)
			}
			if after, _ := os.ReadFile(h.EnvarsPath); string(after) != string(before) {
				t.Errorf("envars.yaml changed:\n%s", after)
			}
			if mine := h.json(h.do("GET", "/envs", nil))["envs"]; !reflect.DeepEqual(mine, map[string]any{"prod": []any{"API_URL"}}) {
				t.Errorf("the owner's entries = %v, want prod still its own", mine)
			}
		})
	}
}

func TestAnEntryWrittenBeforeOwnersIsTheFirstWritersOwn(t *testing.T) {
	cases := []struct {
		name  string
		edits func(h *harness)
		owner map[string]any
		other map[string]any
	}{
		{"until written again it is no key's", func(*harness) {}, map[string]any{}, map[string]any{}},
		{"the first key to write it owns it", func(h *harness) {
			h.do("PUT", "/envs/stg", map[string]string{"API_URL": "https://stg.example.com"})
			h.doAs(otherKey, "PUT", "/envs/stg", map[string]string{"API_URL": "https://elsewhere.example.com"})
		}, map[string]any{"stg": []any{"API_URL"}}, map[string]any{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := answering(t, answers("", "ok"))
			if err := os.WriteFile(h.EnvarsPath, []byte("stg:\n  API_URL: https://old.example.com\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			c.edits(h)

			if got := h.json(h.do("GET", "/envs", nil))["envs"]; !reflect.DeepEqual(got, c.owner) {
				t.Errorf("first key's entries = %v, want %v", got, c.owner)
			}
			if got := h.json(h.doAs(otherKey, "GET", "/envs", nil))["envs"]; !reflect.DeepEqual(got, c.other) {
				t.Errorf("other key's entries = %v, want %v", got, c.other)
			}
		})
	}
}

func TestSessionsBelongToTheKeyThatMadeThem(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		body   any
		status int
	}{
		{"another key does not find it", "GET", "/sessions/shared", nil, http.StatusNotFound},
		{"another key cannot ask it", "POST", "/sessions/shared/query", map[string]any{"prompt": "hi", "respond_within": "10s"}, http.StatusNotFound},
		{"another key cannot delete it", "DELETE", "/sessions/shared", nil, http.StatusNotFound},
		{"another key cannot read its artifacts", "GET", "/sessions/shared/artifacts", nil, http.StatusNotFound},
		{"another key cannot read its job", "GET", "/jobs/j_1", nil, http.StatusNotFound},
		{"another key does not see it listed", "GET", "/sessions", nil, http.StatusOK},
		{"another key may make one of the same name", "POST", "/sessions", map[string]any{"name": "shared"}, http.StatusCreated},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			h := answering(t, answers("s", "ok"))
			h.do("POST", "/sessions", map[string]any{"name": "shared"})
			h.do("POST", "/sessions/shared/query", map[string]any{"prompt": "hi", "respond_within": "10s"})

			w := h.doAs(otherKey, c.method, c.path, c.body)

			if w.Code != c.status || (c.method == "GET" && strings.Contains(w.Body.String(), `"status"`)) {
				t.Errorf("got %d %s, want %d and nothing of the first key's session", w.Code, w.Body, c.status)
			}
			if mine := h.do("GET", "/sessions/shared", nil); mine.Code != http.StatusOK {
				t.Errorf("the owner's session = %d %s, want it still there", mine.Code, mine.Body)
			}
			if job := h.do("GET", "/jobs/j_1", nil); job.Code != http.StatusOK || h.json(job)["session"] != "shared" {
				t.Errorf("the owner's job = %d %s, want it under the name the owner gave", job.Code, job.Body)
			}
		})
	}
}

func TestAPhoneSessionIsNoKeysToReach(t *testing.T) {
	h := answering(t, answers("s", "hi"))
	h.Store.Put(store.Session{Name: "phone", Dir: "/workspace/phone", Kind: store.Interactive})

	listed := h.do("GET", "/sessions", nil)
	got := h.do("GET", "/sessions/phone", nil)

	if strings.Contains(listed.Body.String(), "phone") || got.Code != http.StatusNotFound {
		t.Errorf("GET /sessions = %s; GET /sessions/phone = %d, want neither to show it", listed.Body, got.Code)
	}
}
