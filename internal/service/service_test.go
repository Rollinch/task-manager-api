package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"task-manager-api/internal/auth"
	"task-manager-api/internal/dto"
	"task-manager-api/internal/email"
	"task-manager-api/internal/model"
	"task-manager-api/internal/store"

	_ "github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/require"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mysql"
)

func TestServiceBusinessFlow(t *testing.T) {
	ctx := context.Background()

	mysqlC, err := mysql.Run(ctx, "mysql:8.0.36",
		mysql.WithDatabase("task_manager"),
		mysql.WithUsername("root"),
		mysql.WithPassword("root"),
		mysql.WithScripts(filepath.Join("..", "..", "migrations", "001_init.sql")),
	)
	require.NoError(t, err)
	defer func() { _ = tc.TerminateContainer(mysqlC) }()

	dsn, err := mysqlC.ConnectionString(ctx, "parseTime=true&charset=utf8mb4&loc=Local&multiStatements=true")
	require.NoError(t, err)

	database, err := sql.Open("mysql", dsn)
	require.NoError(t, err)
	defer database.Close()

	require.Eventually(t, func() bool { return database.Ping() == nil }, 30*time.Second, 500*time.Millisecond)

	st := store.New(database)
	authSvc := auth.New("secret", time.Hour)

	var (
		inviteRequests []email.InvitePayload
		inviteMu       sync.Mutex
		inviteErr      error
	)
	emailSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		var payload email.InvitePayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			inviteErr = err
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		inviteMu.Lock()
		inviteRequests = append(inviteRequests, payload)
		inviteMu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer emailSrv.Close()

	svc := New(st, nil, authSvc, email.New(emailSrv.URL, time.Second))
	require.Same(t, authSvc, svc.AuthService())

	_, err = svc.Register(ctx, dto.RegisterRequest{Email: "bad", Password: "short", Name: ""})
	require.ErrorIs(t, err, ErrBadRequest)

	u1, err := svc.Register(ctx, dto.RegisterRequest{Email: "owner@example.com", Password: "Pass12345", Name: "Owner"})
	require.NoError(t, err)
	u2, err := svc.Register(ctx, dto.RegisterRequest{Email: "member@example.com", Password: "Pass12345", Name: "Member"})
	require.NoError(t, err)
	u3, err := st.CreateUser(ctx, "orphan@example.com", "hash3", "Orphan")
	require.NoError(t, err)

	token, err := svc.Login(ctx, dto.LoginRequest{Email: u1.Email, Password: "Pass12345"})
	require.NoError(t, err)
	claims, err := authSvc.ParseToken(token)
	require.NoError(t, err)
	require.EqualValues(t, u1.ID, claims.UserID)

	_, err = svc.Login(ctx, dto.LoginRequest{Email: "missing@example.com", Password: "Pass12345"})
	require.ErrorIs(t, err, ErrUnauthorized)
	_, err = svc.Login(ctx, dto.LoginRequest{Email: u1.Email, Password: "wrong-pass"})
	require.ErrorIs(t, err, ErrUnauthorized)

	team, err := svc.CreateTeam(ctx, u1.ID, dto.CreateTeamRequest{Name: "Backend Team"})
	require.NoError(t, err)
	require.NotZero(t, team.ID)

	teams, err := svc.ListTeams(ctx, u1.ID)
	require.NoError(t, err)
	require.Len(t, teams, 1)
	require.Equal(t, model.RoleOwner, teams[0].Role)

	invite, err := svc.InviteToTeam(ctx, u1.ID, team.ID, dto.InviteRequest{Email: u2.Email})
	require.NoError(t, err)
	require.Equal(t, "sent", invite.Status)
	inviteMu.Lock()
	gotInvites := append([]email.InvitePayload(nil), inviteRequests...)
	inviteMu.Unlock()
	require.NoError(t, inviteErr)
	require.Len(t, gotInvites, 1)
	require.Equal(t, u2.Email, gotInvites[0].Email)

	_, err = svc.InviteToTeam(ctx, u2.ID, team.ID, dto.InviteRequest{Email: u3.Email})
	require.ErrorIs(t, err, ErrForbidden)

	_, err = svc.AcceptInvite(ctx, u3.ID, invite.Token)
	require.ErrorIs(t, err, ErrForbidden)

	accepted, err := svc.AcceptInvite(ctx, u2.ID, invite.Token)
	require.NoError(t, err)
	require.Equal(t, "accepted", accepted.Status)

	memberTeams, err := svc.ListTeams(ctx, u2.ID)
	require.NoError(t, err)
	require.Len(t, memberTeams, 1)
	require.Equal(t, model.RoleMember, memberTeams[0].Role)

	_, err = svc.CreateTeam(ctx, u1.ID, dto.CreateTeamRequest{Name: ""})
	require.ErrorIs(t, err, ErrBadRequest)

	assigneeID := u2.ID
	task, err := svc.CreateTask(ctx, u1.ID, dto.CreateTaskRequest{
		TeamID:      team.ID,
		Title:       "Fix login bug",
		Description: "JWT refresh issue",
		AssigneeID:  &assigneeID,
		Status:      string(model.StatusTodo),
		Priority:    string(model.PriorityMedium),
	})
	require.NoError(t, err)
	require.Equal(t, model.StatusTodo, task.Status)

	defaultTask, err := svc.CreateTask(ctx, u1.ID, dto.CreateTaskRequest{
		TeamID: team.ID,
		Title:  "Document default task behavior",
	})
	require.NoError(t, err)
	require.Nil(t, defaultTask.AssigneeID)
	require.Equal(t, model.StatusTodo, defaultTask.Status)
	require.Equal(t, model.PriorityMedium, defaultTask.Priority)

	_, err = svc.CreateTask(ctx, u1.ID, dto.CreateTaskRequest{
		TeamID:     team.ID,
		Title:      "Bad assignee",
		AssigneeID: &u3.ID,
		Status:     string(model.StatusTodo),
	})
	require.ErrorIs(t, err, ErrBadRequest)

	list, total, err := svc.ListTasks(ctx, u1.ID, dto.TaskFilter{
		TeamID:     team.ID,
		Status:     string(model.StatusTodo),
		AssigneeID: &assigneeID,
		Page:       1,
		PageSize:   20,
	})
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Len(t, list, 1)

	allTasks, total, err := svc.ListTasks(ctx, u1.ID, dto.TaskFilter{TeamID: team.ID})
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Len(t, allTasks, 2)

	_, _, err = svc.ListTasks(ctx, u3.ID, dto.TaskFilter{TeamID: team.ID, Page: 1, PageSize: 20})
	require.ErrorIs(t, err, ErrForbidden)

	newTitle := "Fix login bug v2"
	newStatus := string(model.StatusDone)
	updated, err := svc.UpdateTask(ctx, u1.ID, task.ID, dto.UpdateTaskRequest{Title: &newTitle, Status: &newStatus})
	require.NoError(t, err)
	require.Equal(t, newTitle, updated.Title)
	require.Equal(t, model.StatusDone, updated.Status)

	newDesc := "covers description updates"
	newPriority := string(model.PriorityHigh)
	updatedAssignee := u2.ID
	updatedDefault, err := svc.UpdateTask(ctx, u1.ID, defaultTask.ID, dto.UpdateTaskRequest{
		Description: &newDesc,
		Priority:    &newPriority,
		AssigneeID:  &updatedAssignee,
	})
	require.NoError(t, err)
	require.Equal(t, newDesc, updatedDefault.Description)
	require.Equal(t, model.PriorityHigh, updatedDefault.Priority)
	require.NotNil(t, updatedDefault.AssigneeID)
	require.Equal(t, u2.ID, *updatedDefault.AssigneeID)

	clearAssignee := uint64(0)
	updatedDefault, err = svc.UpdateTask(ctx, u1.ID, defaultTask.ID, dto.UpdateTaskRequest{AssigneeID: &clearAssignee})
	require.NoError(t, err)
	require.Nil(t, updatedDefault.AssigneeID)

	unchanged, err := svc.UpdateTask(ctx, u1.ID, defaultTask.ID, dto.UpdateTaskRequest{})
	require.NoError(t, err)
	require.Equal(t, defaultTask.ID, unchanged.ID)

	_, err = svc.UpdateTask(ctx, u2.ID, task.ID, dto.UpdateTaskRequest{Status: &newStatus})
	require.ErrorIs(t, err, ErrForbidden)

	history, err := svc.TaskHistory(ctx, u1.ID, task.ID)
	require.NoError(t, err)
	require.Len(t, history, 2)

	_, err = svc.TaskHistory(ctx, u3.ID, task.ID)
	require.ErrorIs(t, err, ErrForbidden)

	comment, err := svc.CreateComment(ctx, u2.ID, task.ID, dto.CreateCommentRequest{Body: "Looks good"})
	require.NoError(t, err)
	require.Equal(t, task.ID, comment.TaskID)

	_, err = svc.CreateComment(ctx, u2.ID, task.ID, dto.CreateCommentRequest{Body: "   "})
	require.ErrorIs(t, err, ErrBadRequest)

	summary, err := svc.TeamSummary(ctx)
	require.NoError(t, err)
	require.Len(t, summary, 1)
	require.Equal(t, 2, summary[0].MemberCount)
	require.Equal(t, 1, summary[0].DoneTasksLast7Days)

	top, err := svc.TopCreators(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, top)
	require.Equal(t, u1.ID, top[0].UserID)
	require.Equal(t, 1, top[0].Rank)

	_, err = database.ExecContext(ctx, `
		INSERT INTO tasks(team_id, created_by, assignee_id, title, description, status, priority)
		VALUES (?,?,?,?,?,?,?)`, team.ID, u1.ID, u3.ID, "Orphan task", "", string(model.StatusTodo), string(model.PriorityMedium))
	require.NoError(t, err)

	orphan, err := svc.OrphanTasks(ctx)
	require.NoError(t, err)
	require.Len(t, orphan, 1)
	require.Equal(t, u3.ID, *orphan[0].AssigneeID)
}
