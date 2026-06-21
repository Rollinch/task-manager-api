package store_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"task-manager-api/internal/dto"
	"task-manager-api/internal/model"
	"task-manager-api/internal/store"

	_ "github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/require"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mysql"
)

func TestStoreErrorPaths(t *testing.T) {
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

	s := store.New(database)

	u1, err := s.CreateUser(ctx, "owner@example.com", "hash1", "Owner")
	require.NoError(t, err)
	u2, err := s.CreateUser(ctx, "member@example.com", "hash2", "Member")
	require.NoError(t, err)
	u3, err := s.CreateUser(ctx, "outsider@example.com", "hash3", "Outsider")
	require.NoError(t, err)

	team, err := s.CreateTeam(ctx, "Team A", u1.ID)
	require.NoError(t, err)

	invite, err := s.CreateInvite(ctx, team.ID, u2.Email, u1.ID, 72*time.Hour)
	require.NoError(t, err)

	t.Run("missing rows and role checks", func(t *testing.T) {
		_, err := s.GetUserByEmail(ctx, "missing@example.com")
		require.ErrorIs(t, err, sql.ErrNoRows)

		_, err = s.GetUserByID(ctx, 999999)
		require.ErrorIs(t, err, sql.ErrNoRows)

		_, err = s.GetTeamByID(ctx, 999999)
		require.ErrorIs(t, err, sql.ErrNoRows)

		_, err = s.GetTeamMemberRole(ctx, team.ID, u3.ID)
		require.ErrorIs(t, err, sql.ErrNoRows)

		member, err := s.IsTeamMember(ctx, team.ID, u3.ID)
		require.NoError(t, err)
		require.False(t, member)

		admin, err := s.IsTeamAdmin(ctx, team.ID, u3.ID)
		require.NoError(t, err)
		require.False(t, admin)
	})

	t.Run("invite record helpers and accept branches", func(t *testing.T) {
		stored, err := s.GetInviteByID(ctx, invite.ID)
		require.NoError(t, err)
		require.Equal(t, invite.Token, stored.Token)

		stored, err = s.GetInviteByToken(ctx, invite.Token)
		require.NoError(t, err)
		require.Equal(t, invite.Email, stored.Email)

		require.NoError(t, s.MarkInviteStatus(ctx, invite.Token, "accepted"))
		stored, err = s.GetInviteByToken(ctx, invite.Token)
		require.NoError(t, err)
		require.Equal(t, "accepted", stored.Status)

		accepted, err := s.AcceptInvite(ctx, invite.Token, u2.ID)
		require.NoError(t, err)
		require.Equal(t, "accepted", accepted.Status)

		mismatch, err := s.CreateInvite(ctx, team.ID, u3.Email, u1.ID, 72*time.Hour)
		require.NoError(t, err)
		_, err = s.AcceptInvite(ctx, mismatch.Token, u2.ID)
		require.Error(t, err)

		expired, err := s.CreateInvite(ctx, team.ID, u3.Email, u1.ID, 72*time.Hour)
		require.NoError(t, err)
		_, err = database.ExecContext(ctx, `UPDATE team_invites SET expires_at = NOW() - INTERVAL 1 HOUR WHERE token = ?`, expired.Token)
		require.NoError(t, err)
		_, err = s.AcceptInvite(ctx, expired.Token, u3.ID)
		require.Error(t, err)

		notActive, err := s.CreateInvite(ctx, team.ID, u3.Email, u1.ID, 72*time.Hour)
		require.NoError(t, err)
		_, err = database.ExecContext(ctx, `UPDATE team_invites SET status = 'revoked' WHERE token = ?`, notActive.Token)
		require.NoError(t, err)
		_, err = s.AcceptInvite(ctx, notActive.Token, u3.ID)
		require.Error(t, err)
	})

	assigneeID := u2.ID
	tk, err := s.CreateTask(ctx, &model.Task{
		TeamID:      team.ID,
		CreatedBy:   u1.ID,
		AssigneeID:  &assigneeID,
		Title:       "Task A",
		Description: "desc",
		Status:      model.StatusTodo,
		Priority:    model.PriorityMedium,
	})
	require.NoError(t, err)

	t.Run("update task and list defaults", func(t *testing.T) {
		require.NoError(t, s.UpdateTask(ctx, tk.ID, map[string]any{}))

		items, total, err := s.ListTasks(ctx, dto.TaskFilter{TeamID: team.ID})
		require.NoError(t, err)
		require.Equal(t, 1, total)
		require.Len(t, items, 1)

		items, total, err = s.ListTasks(ctx, dto.TaskFilter{TeamID: team.ID, Page: 1, PageSize: 20})
		require.NoError(t, err)
		require.Equal(t, 1, total)
		require.Len(t, items, 1)
	})

	t.Run("comment and history direct queries", func(t *testing.T) {
		comment, err := s.CreateComment(ctx, tk.ID, u2.ID, "Looks good")
		require.NoError(t, err)
		require.Equal(t, tk.ID, comment.TaskID)

		history, err := s.ListTaskHistory(ctx, tk.ID)
		require.NoError(t, err)
		require.Len(t, history, 0)

		_, err = s.ListTaskHistory(ctx, 999999)
		require.NoError(t, err)
	})
}
