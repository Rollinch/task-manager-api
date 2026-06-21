package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"task-manager-api/internal/auth"
	"task-manager-api/internal/cache"
	"task-manager-api/internal/dto"
	"task-manager-api/internal/email"
	"task-manager-api/internal/model"
	"task-manager-api/internal/security"
	"task-manager-api/internal/store"
)

var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrForbidden    = errors.New("forbidden")
	ErrNotFound     = errors.New("not found")
	ErrBadRequest   = errors.New("bad request")
)

type Service struct {
	store *store.Store
	cache *cache.TaskCache
	auth  *auth.Service
	email *email.Client
}

func New(store *store.Store, cache *cache.TaskCache, authSvc *auth.Service, emailClient *email.Client) *Service {
	return &Service{store: store, cache: cache, auth: authSvc, email: emailClient}
}

func (s *Service) AuthService() *auth.Service { return s.auth }

func (s *Service) Register(ctx context.Context, req dto.RegisterRequest) (*model.User, error) {
	if !strings.Contains(req.Email, "@") || len(req.Password) < 8 || req.Name == "" {
		return nil, ErrBadRequest
	}
	hash, err := security.HashPassword(req.Password)
	if err != nil {
		return nil, err
	}
	return s.store.CreateUser(ctx, req.Email, hash, req.Name)
}

func (s *Service) Login(ctx context.Context, req dto.LoginRequest) (string, error) {
	u, err := s.store.GetUserByEmail(ctx, req.Email)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrUnauthorized
		}
		return "", err
	}
	if err := security.ComparePassword(u.PasswordHash, req.Password); err != nil {
		return "", ErrUnauthorized
	}
	return s.auth.GenerateToken(u.ID, u.Email)
}

func (s *Service) CreateTeam(ctx context.Context, userID uint64, req dto.CreateTeamRequest) (*model.Team, error) {
	if strings.TrimSpace(req.Name) == "" {
		return nil, ErrBadRequest
	}
	return s.store.CreateTeam(ctx, req.Name, userID)
}

func (s *Service) ListTeams(ctx context.Context, userID uint64) ([]model.Team, error) {
	return s.store.ListUserTeams(ctx, userID)
}

func (s *Service) InviteToTeam(ctx context.Context, actorID, teamID uint64, req dto.InviteRequest) (*model.Invite, error) {
	if !strings.Contains(req.Email, "@") {
		return nil, ErrBadRequest
	}
	ok, err := s.store.IsTeamAdmin(ctx, teamID, actorID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrForbidden
	}
	invite, err := s.store.CreateInvite(ctx, teamID, req.Email, actorID, 72*time.Hour)
	if err != nil {
		return nil, err
	}
	sendErr := s.email.SendInvite(ctx, email.InvitePayload{
		Email:   req.Email,
		TeamID:  teamID,
		Token:   invite.Token,
		Subject: "Team invitation",
		Body:    fmt.Sprintf("You were invited to team %d. Token: %s", teamID, invite.Token),
	})
	if sendErr != nil {
		_ = s.store.MarkInviteStatus(ctx, invite.Token, "failed")
		return nil, sendErr
	}
	_ = s.store.MarkInviteStatus(ctx, invite.Token, "sent")
	invite.Status = "sent"
	return invite, nil
}

func (s *Service) AcceptInvite(ctx context.Context, actorID uint64, token string) (*model.Invite, error) {
	if strings.TrimSpace(token) == "" {
		return nil, ErrBadRequest
	}
	user, err := s.store.GetUserByID(ctx, actorID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUnauthorized
		}
		return nil, err
	}
	invite, err := s.store.AcceptInvite(ctx, token, actorID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		if strings.Contains(err.Error(), "email mismatch") {
			return nil, ErrForbidden
		}
		if strings.Contains(err.Error(), "expired") || strings.Contains(err.Error(), "not active") {
			return nil, ErrBadRequest
		}
		return nil, err
	}
	if !strings.EqualFold(user.Email, invite.Email) {
		return nil, ErrForbidden
	}
	return invite, nil
}

func (s *Service) CreateTask(ctx context.Context, actorID uint64, req dto.CreateTaskRequest) (*model.Task, error) {
	if req.TeamID == 0 || strings.TrimSpace(req.Title) == "" {
		return nil, ErrBadRequest
	}
	member, err := s.store.IsTeamMember(ctx, req.TeamID, actorID)
	if err != nil {
		return nil, err
	}
	if !member {
		return nil, ErrForbidden
	}
	if req.AssigneeID != nil {
		assigneeMember, err := s.store.IsTeamMember(ctx, req.TeamID, *req.AssigneeID)
		if err != nil {
			return nil, err
		}
		if !assigneeMember {
			return nil, ErrBadRequest
		}
	}
	task := &model.Task{
		TeamID:      req.TeamID,
		CreatedBy:   actorID,
		AssigneeID:  req.AssigneeID,
		Title:       req.Title,
		Description: req.Description,
		Status:      model.TaskStatus(defaultStr(req.Status, string(model.StatusTodo))),
		Priority:    model.TaskPriority(defaultStr(req.Priority, string(model.PriorityMedium))),
	}
	if !validTaskStatus(string(task.Status)) || !validTaskPriority(string(task.Priority)) {
		return nil, ErrBadRequest
	}
	t, err := s.store.CreateTask(ctx, task)
	if err == nil && s.cache != nil {
		_ = s.cache.InvalidateTeam(ctx, req.TeamID)
	}
	return t, err
}

func (s *Service) ListTasks(ctx context.Context, actorID uint64, f dto.TaskFilter) ([]model.Task, int, error) {
	if f.Page <= 0 {
		f.Page = 1
	}
	if f.PageSize <= 0 || f.PageSize > 100 {
		f.PageSize = 20
	}
	if f.TeamID == 0 {
		return nil, 0, ErrBadRequest
	}
	member, err := s.store.IsTeamMember(ctx, f.TeamID, actorID)
	if err != nil {
		return nil, 0, err
	}
	if !member {
		return nil, 0, ErrForbidden
	}
	var cached struct {
		Items []model.Task `json:"items"`
		Total int          `json:"total"`
	}
	if s.cache != nil {
		if ok, err := s.cache.Get(ctx, f.TeamID, f.Status, f.AssigneeID, f.Page, f.PageSize, &cached); err == nil && ok {
			return cached.Items, cached.Total, nil
		}
	}
	items, total, err := s.store.ListTasks(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	if s.cache != nil {
		_ = s.cache.Set(ctx, f.TeamID, f.Status, f.AssigneeID, f.Page, f.PageSize, map[string]any{"items": items, "total": total}, 5*time.Minute)
	}
	return items, total, nil
}

func (s *Service) UpdateTask(ctx context.Context, actorID, taskID uint64, req dto.UpdateTaskRequest) (*model.Task, error) {
	task, err := s.store.GetTaskByID(ctx, taskID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	member, err := s.store.IsTeamMember(ctx, task.TeamID, actorID)
	if err != nil {
		return nil, err
	}
	if !member {
		return nil, ErrForbidden
	}
	admin, err := s.store.IsTeamAdmin(ctx, task.TeamID, actorID)
	if err != nil {
		return nil, err
	}
	if !admin && task.CreatedBy != actorID {
		return nil, ErrForbidden
	}

	patch := map[string]any{}
	history := []struct{ field, old, new string }{}

	if req.Title != nil && *req.Title != task.Title {
		patch["title"] = *req.Title
		history = append(history, struct{ field, old, new string }{"title", task.Title, *req.Title})
	}
	if req.Description != nil && *req.Description != task.Description {
		patch["description"] = *req.Description
		history = append(history, struct{ field, old, new string }{"description", task.Description, *req.Description})
	}
	if req.Status != nil && *req.Status != string(task.Status) {
		if !validTaskStatus(*req.Status) {
			return nil, ErrBadRequest
		}
		patch["status"] = *req.Status
		history = append(history, struct{ field, old, new string }{"status", string(task.Status), *req.Status})
	}
	if req.Priority != nil && *req.Priority != string(task.Priority) {
		if !validTaskPriority(*req.Priority) {
			return nil, ErrBadRequest
		}
		patch["priority"] = *req.Priority
		history = append(history, struct{ field, old, new string }{"priority", string(task.Priority), *req.Priority})
	}
	if req.AssigneeID != nil {
		if *req.AssigneeID != 0 {
			member, err := s.store.IsTeamMember(ctx, task.TeamID, *req.AssigneeID)
			if err != nil {
				return nil, err
			}
			if !member {
				return nil, ErrBadRequest
			}
		}
		if *req.AssigneeID == 0 {
			patch["assignee_id"] = nil
		} else {
			patch["assignee_id"] = *req.AssigneeID
		}
		old := ""
		if task.AssigneeID != nil {
			old = strconv.FormatUint(*task.AssigneeID, 10)
		}
		newVal := ""
		if req.AssigneeID != nil && *req.AssigneeID != 0 {
			newVal = strconv.FormatUint(*req.AssigneeID, 10)
		}
		history = append(history, struct{ field, old, new string }{"assignee_id", old, newVal})
	}
	if err := s.store.UpdateTask(ctx, task.ID, patch); err != nil {
		return nil, err
	}
	for _, h := range history {
		_ = s.store.AddHistory(ctx, task.ID, actorID, h.field, h.old, h.new)
	}
	if s.cache != nil {
		_ = s.cache.InvalidateTeam(ctx, task.TeamID)
	}
	return s.store.GetTaskByID(ctx, task.ID)
}

func (s *Service) TaskHistory(ctx context.Context, actorID, taskID uint64) ([]model.TaskHistory, error) {
	task, err := s.store.GetTaskByID(ctx, taskID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	member, err := s.store.IsTeamMember(ctx, task.TeamID, actorID)
	if err != nil {
		return nil, err
	}
	if !member {
		return nil, ErrForbidden
	}
	return s.store.ListTaskHistory(ctx, taskID)
}

func (s *Service) CreateComment(ctx context.Context, actorID, taskID uint64, req dto.CreateCommentRequest) (*model.TaskComment, error) {
	task, err := s.store.GetTaskByID(ctx, taskID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	member, err := s.store.IsTeamMember(ctx, task.TeamID, actorID)
	if err != nil {
		return nil, err
	}
	if !member {
		return nil, ErrForbidden
	}
	if strings.TrimSpace(req.Body) == "" {
		return nil, ErrBadRequest
	}
	return s.store.CreateComment(ctx, taskID, actorID, req.Body)
}

func (s *Service) TeamSummary(ctx context.Context) ([]store.TeamSummary, error) {
	return s.store.TeamSummary(ctx)
}

func (s *Service) TopCreators(ctx context.Context) ([]store.TopCreator, error) {
	return s.store.TopCreators(ctx)
}

func (s *Service) OrphanTasks(ctx context.Context) ([]model.Task, error) {
	return s.store.OrphanTasks(ctx)
}

func validTaskStatus(v string) bool {
	switch model.TaskStatus(v) {
	case model.StatusTodo, model.StatusInProgress, model.StatusDone:
		return true
	}
	return false
}

func validTaskPriority(v string) bool {
	switch model.TaskPriority(v) {
	case model.PriorityLow, model.PriorityMedium, model.PriorityHigh, model.PriorityCritical:
		return true
	}
	return false
}

func defaultStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func Roles() []string {
	return []string{string(model.RoleOwner), string(model.RoleAdmin), string(model.RoleMember)}
}

func SortedRoles() []string {
	roles := Roles()
	sort.Strings(roles)
	return roles
}
