package delegation

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/raulaguila/opcode/internal/llm/tools"
)

//go:embed panel/*
var ui embed.FS

func (d *Service) startPanel() error {
	if d.cfg.AdminListen == "" {
		return nil
	}
	listener, err := net.Listen("tcp", d.cfg.AdminListen)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: d.panel(os.Getenv("OPCODE_ADMIN_TOKEN")), ReadTimeout: 5 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 8192}
	stop := context.AfterFunc(d.ctx, func() { _ = srv.Close() })
	d.wg.Go(func() { defer stop(); _ = srv.Serve(listener) })
	return nil
}

func (d *Service) panel(token string) http.Handler {
	files, _ := fs.Sub(ui, "panel")
	assets := http.FileServer(http.FS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		origin := r.Header.Get("Origin")
		if r.Host != d.cfg.AdminListen || origin != "" && origin != "http://"+d.cfg.AdminListen {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			assets.ServeHTTP(w, r)
			return
		}
		if len(token) < 32 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 2048)
		result, err := d.panelRequest(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
	})
}

func (d *Service) panelRequest(r *http.Request) (any, error) {
	ctx := r.Context()
	id := r.URL.Query().Get("id")
	switch r.Method + " " + r.URL.Path {
	case "GET /api/status":
		return d.overview(ctx), nil
	case "GET /api/task":
		return d.result(ctx, resultArg{ID: id})
	case "GET /api/diff":
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		return d.diff(ctx, diffArg{ID: id, Offset: offset})
	case "GET /api/inspect":
		return d.inspectInterrupted(ctx, id)
	case "POST /api/action":
		var a struct{ Action, ID, Revision, Profile string }
		if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&a) != nil {
			return nil, fmt.Errorf("expected JSON")
		}
		switch a.Action {
		case "model":
			if a.Profile != "" {
				if _, err := selectModel(d.agent, a.Profile); err != nil {
					return nil, err
				}
			}
			d.mu.Lock()
			d.preferred = a.Profile
			d.mu.Unlock()
			return true, nil
		case "cancel":
			return d.cancelTask(ctx, taskArg{a.ID})
		case "resume":
			return d.resume(ctx, revisionArg{a.ID, a.Revision})
		case "commit", "push":
			return true, Approve(ctx, d.cfg, a.ID, a.Action, a.Revision)
		}
	}
	return nil, fmt.Errorf("unknown action")
}

func (d *Service) overview(ctx context.Context) any {
	projects, _ := d.projects(ctx, struct{}{})
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	var tags struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	_ = ollamaRequest(ctx, "/api/tags", nil, &tags)
	var models map[string]json.RawMessage
	_ = json.Unmarshal(d.agent["models"], &models)
	load, _ := os.ReadFile("/proc/loadavg")
	mem, _ := os.ReadFile("/proc/meminfo")
	memLines := strings.SplitN(string(mem), "\n", 4)
	gpu, _ := exec.CommandContext(ctx, "/usr/bin/nvidia-smi", "--query-gpu=name,utilization.gpu,memory.used,memory.total", "--format=csv,noheader").Output()
	d.mu.Lock()
	defer d.mu.Unlock()
	tasks := d.page("", 0, 500)
	return map[string]any{"projects": projects.(map[string]any)["projects"], "tasks": tasks, "unavailable_tasks": slices.Clone(d.unavailable), "events": slices.Clone(d.events), "active": len(d.jobs),
		"load": strings.Fields(string(load)), "memory": memLines[:min(3, len(memLines))], "gpu": strings.TrimSpace(string(gpu)),
		"models": tags.Models, "profiles": slices.Sorted(maps.Keys(models)), "preferred": d.preferred}
}

func (d *Service) inspectInterrupted(ctx context.Context, id string) (map[string]string, error) {
	t, loadErr := d.get(id)
	if loadErr != nil || t.State != "interrupted" {
		return nil, fmt.Errorf("requires interrupted task")
	}
	if _, err := os.Lstat(d.tree(id)); os.IsNotExist(err) {
		return map[string]string{"revision": ""}, nil
	}
	rev, _, err := d.snapshot(ctx, t)
	if err != nil {
		return nil, err
	}
	diff, err := git(ctx, d.tree(id), "diff", "--no-ext-diff", "--no-textconv", t.Request.Base, rev, "--")
	return map[string]string{"revision": rev, "diff": tools.RedactCredentials(diff)}, err
}
