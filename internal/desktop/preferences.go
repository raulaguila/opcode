package desktop

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/fileutil"
)

// ---- preferences

type Setting struct {
	Path     string `json:"path"`
	Label    string `json:"label"`
	Category string `json:"category"`
	Advanced bool   `json:"advanced"`
	Help     string `json:"help"`
	Value    string `json:"value"`
	Origin   string `json:"origin"`
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	values, origins := map[string]string{}, map[string]string{}
	for _, v := range config.EffectiveConfiguration() {
		values[v.Path], origins[v.Path] = fmt.Sprint(v.Value), v.Origin
	}
	out := []Setting{}
	for _, item := range config.UserSettings {
		label := item.Label
		if pt, en, ok := strings.Cut(label, " / "); ok {
			label = config.Text(pt, en)
		}
		out = append(out, Setting{item.Path, label, item.Category, item.Advanced, item.Help, values[item.Path], origins[item.Path]})
	}
	global, _ := config.Paths(s.app.Workspace())
	reply(w, http.StatusOK, map[string]any{"path": fileutil.HomeRelative(global), "settings": out})
}

func (s *Server) saveSetting(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Path  string `json:"path"`
		Value string `json:"value"`
	}
	if err := decode(r, &request); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err := config.SaveUserSetting(request.Path, request.Value, false); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, http.StatusOK, map[string]bool{"saved": true})
}
