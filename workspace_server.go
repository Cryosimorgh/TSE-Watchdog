package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
)

type WorkspaceEnvelope struct {
	Revision string          `json:"revision"`
	Token    string          `json:"token,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
}

func validWorkspace(raw []byte) bool {
	if len(raw) < 2 || len(raw) > 4<<20 {
		return false
	}
	var v struct {
		Version    int               `json:"version"`
		Appearance map[string]any    `json:"appearance"`
		Lists      []json.RawMessage `json:"lists"`
	}
	return json.Unmarshal(raw, &v) == nil && v.Version == 1 && v.Appearance != nil && len(v.Lists) <= 60
}
func workspaceSync(path string) http.HandlerFunc {
	token := randomToken()
	var mu sync.Mutex
	return func(w http.ResponseWriter, r *http.Request) {
		if !localRequest(r) {
			http.Error(w, "Local access only", 403)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		raw, e := os.ReadFile(path)
		if e != nil && !os.IsNotExist(e) {
			http.Error(w, "Workspace read failed", 500)
			return
		}
		if len(raw) > 0 && !validWorkspace(raw) {
			http.Error(w, "Invalid saved workspace; inspect backup", 500)
			return
		}
		rev := configDigest(raw)
		if r.Method == "GET" {
			_ = json.NewEncoder(w).Encode(WorkspaceEnvelope{rev, token, raw})
			return
		}
		if r.Method != "POST" {
			http.Error(w, "GET or POST", 405)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
		var x WorkspaceEnvelope
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		if d.Decode(&x) != nil {
			http.Error(w, "Invalid workspace request", 400)
			return
		}
		var extra any
		if d.Decode(&extra) != io.EOF || x.Token != token || !validWorkspace(x.Data) {
			http.Error(w, "Invalid workspace or token", 400)
			return
		}
		if x.Revision != rev {
			http.Error(w, "Workspace changed; load or export before overwriting", 409)
			return
		}
		if len(raw) > 0 {
			if e = atomicWrite(path+".bak", raw); e != nil {
				http.Error(w, "Backup failed", 500)
				return
			}
		}
		if e = atomicWrite(path, x.Data); e != nil {
			http.Error(w, fmt.Sprint("Save failed"), 500)
			return
		}
		_ = json.NewEncoder(w).Encode(WorkspaceEnvelope{Revision: configDigest(x.Data), Token: token})
	}
}
