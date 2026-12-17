package desktop

import (
	"errors"
	"net/http"

	"github.com/raulaguila/opcode/internal/config"
)

// routes adds the endpoints behind the dialogs: models, conversations,
// answers, preferences and connections.
func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/models", s.models)
	mux.HandleFunc("POST /api/model", s.selectModel)
	mux.HandleFunc("POST /api/model/context", s.setContext)
	mux.HandleFunc("POST /api/model/reasoning", s.setReasoning)
	mux.HandleFunc("GET /api/files", s.files)
	mux.HandleFunc("GET /api/conversations", s.conversations)
	mux.HandleFunc("GET /api/sessions/{id}/preview", s.inProject(s.preview))
	mux.HandleFunc("POST /api/sessions/{id}/rename", s.inProject(s.rename))
	mux.HandleFunc("POST /api/sessions/{id}/archive", s.inProject(s.archive))
	mux.HandleFunc("POST /api/sessions/{id}/export", s.inProject(s.export))
	mux.HandleFunc("POST /api/sessions/{id}/answer", s.inProject(s.answer))
	mux.HandleFunc("GET /api/sessions/{id}/changes", s.inProject(s.changes))
	mux.HandleFunc("GET /api/sessions/{id}/context", s.inProject(s.context))
	mux.HandleFunc("POST /api/sessions/{id}/context", s.inProject(s.context))
	mux.HandleFunc("POST /api/sessions/{id}/changes/{turn}", s.inProject(s.review))
	mux.HandleFunc("GET /api/settings", s.settings)
	mux.HandleFunc("POST /api/settings", s.saveSetting)
	mux.HandleFunc("GET /api/connections", s.connections)
	mux.HandleFunc("POST /api/connections/test", s.testConnection)
	mux.HandleFunc("POST /api/connections/save", s.saveConnection)
	mux.HandleFunc("POST /api/connections/delete", s.deleteConnection)
	mux.HandleFunc("POST /api/connections/enabled", s.enableConnection)
	mux.HandleFunc("POST /api/integrations/lsp", s.enableLanguageServer)
}

// guard refuses configuration changes while a run is going.
func (s *Server) guard() error {
	if s.app.CoderAgent.IsBusy() {
		return errors.New(config.Text("aguarde ou cancele a execução antes de alterar configurações", "wait for or cancel the run before changing settings"))
	}
	return nil
}
