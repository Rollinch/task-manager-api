package service

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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

func TestServiceErrorPaths(t *testing.T) {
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

	okEmailSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer okEmailSrv.Close()

	failEmailSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failEmailSrv.Close()

	svc := New(st, nil, authSvc, email.New(okEmailSrv.URL, time.Second))
	svcFail := New(st, nil, authSvc, email.New(failEmailSrv.URL, time.Second))

	u1, err := svc.Register(ctx, dto.RegisterRequest{Email: "owner@example.com", Password: "Pass12345", Name: "Owner"})
	require.NoError(t, err)
	u2, err := svc.Register(ctx, dto.RegisterRequest{Email: "member@example.com", Password: "Pass12345", Name: "Member"})
	require.NoError(t, err)
	u3, err := st.CreateUser(ctx, "outsider@example.com", "hash", "Outsider")
	require.NoError(t, err)

	team, err := svc.CreateTeam(ctx, u1.ID, dto.CreateTeamRequest{Name: "Team A"})
	require.NoError(t, err)

	invite, err := svc.InviteToTeam(ctx, u1.ID, team.ID, dto.InviteRequest{Email: u2.Email})
	require.NoError(t, err)
	_, err = svc.AcceptInvite(ctx, u2.ID, invite.Token)
	require.NoError(t, err)

	t.Run("invite validation and permission", func(t *testing.T) {
		_, err := svc.InviteToTeam(ctx, u1.ID, team.ID, dto.InviteRequest{Email: "bad"})
		require.ErrorIs(t, err, ErrBadRequest)

		_, err = svc.InviteToTeam(ctx, u2.ID, team.ID, dto.InviteRequest{Email: u3.Email})
		require.ErrorIs(t, err, ErrForbidden)
	})

	t.Run("invite email failure marks failed", func(t *testing.T) {
		inviteFail, err := svcFail.InviteToTeam(ctx, u1.ID, team.ID, dto.InviteRequest{Email: u3.Email})
		require.Error(t, err)
		require.Nil(t, inviteFail)

		var token, status string
		require.NoError(t, database.QueryRowContext(ctx, `SELECT token, status FROM team_invites WHERE email = ? ORDER BY id DESC LIMIT 1`, u3.Email).Scan(&token, &status))
		require.Equal(t, "failed", status)

		stored, err := st.GetInviteByToken(ctx, token)
		require.NoError(t, err)
		require.Equal(t, "failed", stored.Status)
	})

	t.Run("accept invite validation branches", func(t *testing.T) {
		_, err := svc.AcceptInvite(ctx, u2.ID, "")
		require.ErrorIs(t, err, ErrBadRequest)

		_, err = svc.AcceptInvite(ctx, 99999, invite.Token)
		require.ErrorIs(t, err, ErrUnauthorized)

		_, err = svc.AcceptInvite(ctx, u1.ID, "missing-token")
		require.ErrorIs(t, err, ErrNotFound)

		wrong, err := svc.InviteToTeam(ctx, u1.ID, team.ID, dto.InviteRequest{Email: u3.Email})
		require.NoError(t, err)
		_, err = svc.AcceptInvite(ctx, u1.ID, wrong.Token)
		require.ErrorIs(t, err, ErrForbidden)

		expired, err := svc.InviteToTeam(ctx, u1.ID, team.ID, dto.InviteRequest{Email: u3.Email})
		require.NoError(t, err)
		_, err = database.ExecContext(ctx, `UPDATE team_invites SET expires_at = NOW() - INTERVAL 1 HOUR WHERE token = ?`, expired.Token)
		require.NoError(t, err)
		_, err = svc.AcceptInvite(ctx, u3.ID, expired.Token)
		require.ErrorIs(t, err, ErrBadRequest)

		notActive, err := svc.InviteToTeam(ctx, u1.ID, team.ID, dto.InviteRequest{Email: u3.Email})
		require.NoError(t, err)
		_, err = database.ExecContext(ctx, `UPDATE team_invites SET status = 'revoked' WHERE token = ?`, notActive.Token)
		require.NoError(t, err)
		_, err = svc.AcceptInvite(ctx, u3.ID, notActive.Token)
		require.ErrorIs(t, err, ErrBadRequest)
	})

	// create a task for the rest of the branches
	assigneeID := u2.ID
	task, err := svc.CreateTask(ctx, u1.ID, dto.CreateTaskRequest{
		TeamID:      team.ID,
		Title:       "Task A",
		Description: "desc",
		AssigneeID:  &assigneeID,
		Status:      string(model.StatusTodo),
		Priority:    string(model.PriorityMedium),
	})
	require.NoError(t, err)

	t.Run("task creation validation", func(t *testing.T) {
		_, err := svc.CreateTask(ctx, u1.ID, dto.CreateTaskRequest{Title: "no team"})
		require.ErrorIs(t, err, ErrBadRequest)

		_, err = svc.CreateTask(ctx, u3.ID, dto.CreateTaskRequest{TeamID: team.ID, Title: "forbidden"})
		require.ErrorIs(t, err, ErrForbidden)

		badAssignee := u3.ID
		_, err = svc.CreateTask(ctx, u1.ID, dto.CreateTaskRequest{TeamID: team.ID, Title: "bad assignee", AssigneeID: &badAssignee})
		require.ErrorIs(t, err, ErrBadRequest)

		_, err = svc.CreateTask(ctx, u1.ID, dto.CreateTaskRequest{TeamID: team.ID, Title: "bad status", Status: "later"})
		require.ErrorIs(t, err, ErrBadRequest)

		_, err = svc.CreateTask(ctx, u1.ID, dto.CreateTaskRequest{TeamID: team.ID, Title: "bad priority", Priority: "urgent"})
		require.ErrorIs(t, err, ErrBadRequest)
	})

	t.Run("task listing validation", func(t *testing.T) {
		_, _, err := svc.ListTasks(ctx, u1.ID, dto.TaskFilter{})
		require.ErrorIs(t, err, ErrBadRequest)

		_, _, err = svc.ListTasks(ctx, u3.ID, dto.TaskFilter{TeamID: team.ID, Page: 1, PageSize: 20})
		require.ErrorIs(t, err, ErrForbidden)
	})

	t.Run("task update validation", func(t *testing.T) {
		_, err := svc.UpdateTask(ctx, u1.ID, 999999, dto.UpdateTaskRequest{Status: ptrStringSvc(string(model.StatusDone))})
		require.ErrorIs(t, err, ErrNotFound)

		_, err = svc.UpdateTask(ctx, u3.ID, task.ID, dto.UpdateTaskRequest{Status: ptrStringSvc(string(model.StatusDone))})
		require.ErrorIs(t, err, ErrForbidden)

		_, err = svc.UpdateTask(ctx, u2.ID, task.ID, dto.UpdateTaskRequest{Status: ptrStringSvc(string(model.StatusDone))})
		require.ErrorIs(t, err, ErrForbidden)

		_, err = svc.UpdateTask(ctx, u1.ID, task.ID, dto.UpdateTaskRequest{Status: ptrStringSvc("later")})
		require.ErrorIs(t, err, ErrBadRequest)

		_, err = svc.UpdateTask(ctx, u1.ID, task.ID, dto.UpdateTaskRequest{Priority: ptrStringSvc("urgent")})
		require.ErrorIs(t, err, ErrBadRequest)

		badAssignee := u3.ID
		_, err = svc.UpdateTask(ctx, u1.ID, task.ID, dto.UpdateTaskRequest{AssigneeID: &badAssignee})
		require.ErrorIs(t, err, ErrBadRequest)
	})

	t.Run("history and comment validation", func(t *testing.T) {
		_, err := svc.TaskHistory(ctx, u1.ID, 999999)
		require.ErrorIs(t, err, ErrNotFound)

		_, err = svc.TaskHistory(ctx, u3.ID, task.ID)
		require.ErrorIs(t, err, ErrForbidden)

		_, err = svc.CreateComment(ctx, u1.ID, 999999, dto.CreateCommentRequest{Body: "hello"})
		require.ErrorIs(t, err, ErrNotFound)

		_, err = svc.CreateComment(ctx, u3.ID, task.ID, dto.CreateCommentRequest{Body: "hello"})
		require.ErrorIs(t, err, ErrForbidden)

		_, err = svc.CreateComment(ctx, u1.ID, task.ID, dto.CreateCommentRequest{Body: "   "})
		require.ErrorIs(t, err, ErrBadRequest)
	})
}

func ptrStringSvc(v string) *string { return &v }
