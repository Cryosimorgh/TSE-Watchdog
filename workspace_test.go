package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceModuleRegistry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.json")
	write := func(p, s string) {
		t.Helper()
		if e := os.WriteFile(p, []byte(s), 0600); e != nil {
			t.Fatal(e)
		}
	}
	valid := `{"id":"test","title":"Test module","type":"table","source":"report.rows","pages":["live"],"fields":[{"key":"Ask","label":"Ask","format":"irr"}]}`
	write(path, valid)
	r := readModules(dir)
	if len(r.Modules) != 1 || len(r.Errors) != 0 || r.Modules[0].Limit != 10 {
		t.Fatalf("registry: %+v", r)
	}
	write(path, strings.Replace(valid, "Test module", "Updated", 1))
	if r = readModules(dir); r.Modules[0].Title != "Updated" {
		t.Fatal("edit not detected")
	}
	write(filepath.Join(dir, "bad.json"), strings.Replace(valid, `"Ask","label"`, `"__proto__","label"`, 1))
	write(filepath.Join(dir, "duplicate.json"), valid)
	write(filepath.Join(dir, "code.json"), strings.Replace(valid, `"table"`, `"javascript"`, 1))
	write(filepath.Join(dir, "trailing.json"), valid+"{}")
	write(filepath.Join(dir, "ignored.js"), "not executed")
	r = readModules(dir)
	if len(r.Modules) != 1 || len(r.Errors) != 4 {
		t.Fatalf("validation: %+v", r)
	}
	for _, p := range []string{"sample.json", "duplicate.json"} {
		if e := os.Remove(filepath.Join(dir, p)); e != nil {
			t.Fatal(e)
		}
	}
	if r = readModules(dir); len(r.Modules) != 0 {
		t.Fatalf("removal: %+v", r)
	}
}
func TestWorkspaceRoutes(t *testing.T) {
	s, e := openStore(filepath.Join(t.TempDir(), defaultDB))
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	c := defaults()
	c.ModuleDir = t.TempDir()
	p := filepath.Join(c.ModuleDir, "demo.json")
	if e = os.WriteFile(p, []byte(`{"id":"note","title":"Note","type":"text","source":"static","pages":["all"],"text":"Demo"}`), 0600); e != nil {
		t.Fatal(e)
	}
	mux := dashboardRoutes(&App{}, s, true, c)
	for path, match := range map[string]string{"/settings": "workspace-settings", "/bookmarks": "workspace-bookmarks", "/research": "data-research-rows", "/web/workspace.js": "wd-sort", "/web/workspace.css": "wd-col-hidden"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), match) {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/modules", nil))
	var r ModuleRegistry
	if e = json.Unmarshal(w.Body.Bytes(), &r); e != nil || len(r.Modules) != 1 {
		t.Fatalf("registry response: %+v %v", r, e)
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/modules", nil))
	if w.Code != 405 {
		t.Fatal("module registry accepted mutation")
	}
}

func TestLocalConfigurationEditor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	original := []byte(`{"PollSeconds":60}`)
	if e := os.WriteFile(path, original, 0600); e != nil {
		t.Fatal(e)
	}
	h := configHandler(path, false)
	request := func(method, body, token string, local bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:8080/api/settings/config", strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:33443"
		if !local {
			r.RemoteAddr = "192.0.2.1:9999"
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Watchdog-Token", token)
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	if w := request("GET", "", "", false); w.Code != 403 {
		t.Fatal("remote configuration read")
	}
	w := request("GET", "", "", true)
	var s struct {
		Revision, Token string
		Config          Config
	}
	if e := json.Unmarshal(w.Body.Bytes(), &s); e != nil || w.Code != 200 {
		t.Fatal(w.Code, w.Body.String(), e)
	}
	if s.Config.PollSeconds != 60 {
		t.Fatal("config defaults")
	}
	s.Config.PollSeconds = 90
	payload, _ := json.Marshal(map[string]any{"Revision": s.Revision, "Config": s.Config})
	if w = request("POST", string(payload), "bad", true); w.Code != 403 {
		t.Fatal("missing token accepted")
	}
	if w = request("POST", string(payload), s.Token, true); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = request("POST", string(payload), s.Token, true); w.Code != 409 {
		t.Fatal("stale revision accepted")
	}
	c, e := load(path)
	if e != nil || c.PollSeconds != 90 {
		t.Fatal(c, e)
	}
	bak, e := os.ReadFile(path + ".bak")
	if e != nil || string(bak) != string(original) {
		t.Fatal("backup not retained")
	}
	if _, e = validateWorkspaceConfig([]byte(`{"RiskFraction":0.5}`)); e == nil {
		t.Fatal("invalid risk accepted")
	}
}
