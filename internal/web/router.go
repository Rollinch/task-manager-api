package web

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"task-manager-api/internal/auth"
	"task-manager-api/internal/dto"
	"task-manager-api/internal/service"

	"github.com/go-chi/chi/v5"
)

type API struct {
	Svc     *service.Service
	Auth    *auth.Service
	Limiter *RateLimiter
}

func New(svc *service.Service, authSvc *auth.Service) *API {
	return &API{Svc: svc, Auth: authSvc, Limiter: NewRateLimiter(100, time.Minute)}
}

func (a *API) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(MetricsMiddleware)

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Mount("/metrics", MetricsHandler())

	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/register", a.register)
		r.Post("/login", a.login)

		r.Group(func(r chi.Router) {
			r.Use(AuthMiddleware(a.Auth))
			r.Use(RateLimitMiddleware(a.Limiter))

			r.Post("/teams", a.createTeam)
			r.Get("/teams", a.listTeams)
			r.Post("/teams/{id}/invite", a.inviteToTeam)
			r.Post("/invites/{token}/accept", a.acceptInvite)

			r.Post("/tasks", a.createTask)
			r.Get("/tasks", a.listTasks)
			r.Put("/tasks/{id}", a.updateTask)
			r.Get("/tasks/{id}/history", a.taskHistory)
			r.Post("/tasks/{id}/comments", a.createComment)

			r.Get("/reports/teams-summary", a.teamsSummary)
			r.Get("/reports/top-creators", a.topCreators)
			r.Get("/reports/orphan-tasks", a.orphanTasks)
		})
	})
	return r
}

func (a *API) register(w http.ResponseWriter, r *http.Request) {
	var req dto.RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	u, err := a.Svc.Register(r.Context(), req)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var req dto.LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	token, err := a.Svc.Login(r.Context(), req)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.AuthResponse{Token: token})
}

func (a *API) createTeam(w http.ResponseWriter, r *http.Request) {
	uid := mustUserID(r)
	var req dto.CreateTeamRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	t, err := a.Svc.CreateTeam(r.Context(), uid, req)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (a *API) listTeams(w http.ResponseWriter, r *http.Request) {
	uid := mustUserID(r)
	items, err := a.Svc.ListTeams(r.Context(), uid)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *API) inviteToTeam(w http.ResponseWriter, r *http.Request) {
	uid := mustUserID(r)
	id, _ := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	var req dto.InviteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	invite, err := a.Svc.InviteToTeam(r.Context(), uid, id, req)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, invite)
}

func (a *API) acceptInvite(w http.ResponseWriter, r *http.Request) {
	uid := mustUserID(r)
	token := chi.URLParam(r, "token")
	invite, err := a.Svc.AcceptInvite(r.Context(), uid, token)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, invite)
}

func (a *API) createTask(w http.ResponseWriter, r *http.Request) {
	uid := mustUserID(r)
	var req dto.CreateTaskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	t, err := a.Svc.CreateTask(r.Context(), uid, req)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (a *API) listTasks(w http.ResponseWriter, r *http.Request) {
	uid := mustUserID(r)
	teamID, _ := strconv.ParseUint(r.URL.Query().Get("team_id"), 10, 64)
	var assigneeID *uint64
	if v := r.URL.Query().Get("assignee_id"); v != "" {
		x, _ := strconv.ParseUint(v, 10, 64)
		assigneeID = &x
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page <= 0 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	items, total, err := a.Svc.ListTasks(r.Context(), uid, dto.TaskFilter{
		TeamID:     teamID,
		Status:     r.URL.Query().Get("status"),
		AssigneeID: assigneeID,
		Page:       page,
		PageSize:   pageSize,
	})
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": total,
		"page":  page,
		"size":  pageSize,
	})
}

func (a *API) updateTask(w http.ResponseWriter, r *http.Request) {
	uid := mustUserID(r)
	id, _ := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	var req dto.UpdateTaskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	t, err := a.Svc.UpdateTask(r.Context(), uid, id, req)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (a *API) taskHistory(w http.ResponseWriter, r *http.Request) {
	uid := mustUserID(r)
	id, _ := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	h, err := a.Svc.TaskHistory(r.Context(), uid, id)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

func (a *API) createComment(w http.ResponseWriter, r *http.Request) {
	uid := mustUserID(r)
	id, _ := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	var req dto.CreateCommentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	c, err := a.Svc.CreateComment(r.Context(), uid, id, req)
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (a *API) teamsSummary(w http.ResponseWriter, r *http.Request) {
	items, err := a.Svc.TeamSummary(r.Context())
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *API) topCreators(w http.ResponseWriter, r *http.Request) {
	items, err := a.Svc.TopCreators(r.Context())
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *API) orphanTasks(w http.ResponseWriter, r *http.Request) {
	items, err := a.Svc.OrphanTasks(r.Context())
	if err != nil {
		writeSvcErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func mustUserID(r *http.Request) uint64 {
	uid, _ := UserIDFromContext(r.Context())
	return uid
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func writeSvcErr(w http.ResponseWriter, err error) {
	switch err {
	case service.ErrBadRequest:
		writeErr(w, http.StatusBadRequest, err)
	case service.ErrUnauthorized:
		writeErr(w, http.StatusUnauthorized, err)
	case service.ErrForbidden:
		writeErr(w, http.StatusForbidden, err)
	case service.ErrNotFound:
		writeErr(w, http.StatusNotFound, err)
	default:
		writeErr(w, http.StatusInternalServerError, err)
	}
}
