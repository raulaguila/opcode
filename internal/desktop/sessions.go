package desktop

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/fileutil"
	"github.com/raulaguila/opcode/internal/interaction"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/raulaguila/opcode/internal/message"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/raulaguila/opcode/internal/transcript"
)

// ---- conversations

type ConversationItem struct {
	SessionBrief
	Archived bool    `json:"archived"`
	Busy     bool    `json:"busy"`
	Failed   bool    `json:"failed"`   // its last run stopped on an error
	Planning bool    `json:"planning"` // its plan has steps left
	Cost     float64 `json:"cost"`
}

func catalogOf() *session.Catalog {
	cfg := config.Get()
	return session.NewCatalog(cfg.WorkingDir, cfg.Data.Directory)
}

func (s *Server) inProject(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.app.Workflows.Owns(r.Context(), r.PathValue("id")) {
			fail(w, http.StatusNotFound, errors.New("session not found"))
			return
		}
		next(w, r)
	}
}

func (s *Server) projectSessions(ctx context.Context) ([]session.Session, error) {
	ids, err := s.app.Workflows.SessionIDs(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.app.Sessions.List(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(list, func(item session.Session) bool { return !ids[item.ID] || item.ParentSessionID != "" }), nil
}

func (s *Server) conversations(w http.ResponseWriter, r *http.Request) {
	list, err := s.projectSessions(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	archived := map[string]bool{}
	if snapshot, _, err := catalogOf().Snapshot(); err == nil {
		for id, state := range snapshot {
			archived[id] = state.Archived
		}
	}
	slices.SortFunc(list, func(a, b session.Session) int { return int(b.UpdatedAt - a.UpdatedAt) })
	out := []ConversationItem{}
	for _, item := range list {
		entry := ConversationItem{SessionBrief: brief(item), Archived: archived[item.ID], Busy: s.app.CoderAgent.IsSessionBusy(item.ID), Cost: item.Cost}
		s.mu.Lock()
		entry.Failed = s.failures[item.ID] != ""
		s.mu.Unlock()
		if task, err := s.app.Workflows.Get(r.Context(), item.ID); err == nil {
			for _, step := range task.Steps {
				entry.Planning = entry.Planning || step.Status != "completed"
			}
		}
		out = append(out, entry)
	}
	reply(w, http.StatusOK, out)
}

// preview is a conversation's last prompt from you and the reply to it.
func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	turn, err := s.lastTurn(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	var prompt, answer, model string
	for _, msg := range turn {
		text := strings.TrimSpace(msg.Content().String())
		switch {
		case msg.Role == message.User && !msg.IsApplication():
			prompt = text
		case msg.Role == message.Assistant:
			if text != "" {
				answer = text
			}
			if msg.Model != "" {
				model = string(msg.Model)
			}
		}
	}
	var steps []Step
	for _, entry := range project(turn) {
		steps = append(steps, entry.Steps...)
	}
	result := map[string]any{"prompt": prompt, "reply": answer, "steps": steps}
	if _, label, ok := strings.Cut(model, "."); ok {
		model = label
	}
	result["model"] = model
	if task, err := s.app.Workflows.Get(r.Context(), r.PathValue("id")); err == nil {
		done := 0
		for _, step := range task.Steps {
			if step.Status == "completed" {
				done++
			}
		}
		result["mode"], result["plan_done"], result["plan_total"] = task.Mode, done, len(task.Steps)
	}
	reply(w, http.StatusOK, result)
}

// manageable refuses changes to a conversation that is still running.
func (s *Server) manageable(w http.ResponseWriter, r *http.Request) (session.Session, bool) {
	current, err := s.app.Sessions.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return current, false
	}
	if s.app.CoderAgent.IsSessionBusy(current.ID) {
		fail(w, http.StatusConflict, errors.New(config.Text("aguarde ou cancele esta conversa antes de gerenciá-la", "wait for or cancel this conversation before managing it")))
		return current, false
	}
	return current, true
}

func (s *Server) rename(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Title string `json:"title"`
	}
	if err := decode(r, &request); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	current, ok := s.manageable(w, r)
	if !ok {
		return
	}
	current.Title = strings.TrimSpace(request.Title)
	if current.Title == "" || len(current.Title) > 200 {
		fail(w, http.StatusBadRequest, errors.New(config.Text("use um título entre 1 e 200 caracteres", "use a title between 1 and 200 characters")))
		return
	}
	saved, err := s.app.Sessions.Rename(r.Context(), current.ID, current.Title)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, brief(saved))
}

func (s *Server) archive(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Archived bool `json:"archived"`
	}
	if err := decode(r, &request); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	current, ok := s.manageable(w, r)
	if !ok {
		return
	}
	if err := catalogOf().Archive(current.ID, request.Archived); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]bool{"archived": request.Archived})
}

func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	current, ok := s.manageable(w, r)
	if !ok {
		return
	}
	messages, err := s.app.Messages.List(r.Context(), current.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	cfg := config.Get()
	path, err := transcript.Save(cfg.Data.Directory, cfg.WorkingDir, current, messages, tools.RedactCredentials)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, http.StatusOK, map[string]string{"path": fileutil.HomeRelative(path)})
}

// answer replies to the agent's pending question: one text, or one item
// per question of a batch.
func (s *Server) answer(w http.ResponseWriter, r *http.Request) {
	var request struct {
		QuestionID string                   `json:"question_id"`
		Text       string                   `json:"text"`
		Answers    []interaction.AnswerItem `json:"answers"`
	}
	if err := decode(r, &request); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	var err error
	if len(request.Answers) > 0 {
		err = s.app.Questions.AnswerBatch(id, request.QuestionID, request.Answers)
	} else {
		err = s.app.Questions.Answer(id, request.QuestionID, request.Text)
	}
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, http.StatusOK, map[string]bool{"answered": true})
}
