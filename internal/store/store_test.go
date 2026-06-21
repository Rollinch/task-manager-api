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

func TestStore_UserTeamTaskFlow(t *testing.T) {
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

	require.Eventually(t, func() bool {
		return database.Ping() == nil
	}, 30*time.Second, 500*time.Millisecond)

	s := store.New(database)

	u1, err := s.CreateUser(ctx, "owner@example.com", "hash1", "Owner")
	require.NoError(t, err)
	u2, err := s.CreateUser(ctx, "member@example.com", "hash2", "Member")
	require.NoError(t, err)

	team, err := s.CreateTeam(ctx, "Team A", u1.ID)
	require.NoError(t, err)

	invite, err := s.CreateInvite(ctx, team.ID, "member@example.com", u1.ID, 72*time.Hour)
	require.NoError(t, err)
	require.NotZero(t, invite.ID)
	require.Equal(t, "pending", invite.Status)

	accepted, err := s.AcceptInvite(ctx, invite.Token, u2.ID)
	require.NoError(t, err)
	require.Equal(t, "accepted", accepted.Status)

	tk, err := s.CreateTask(ctx, &model.Task{
		TeamID:      team.ID,
		CreatedBy:   u1.ID,
		AssigneeID:  &u2.ID,
		Title:       "Task 1",
		Description: "desc",
		Status:      model.StatusTodo,
		Priority:    model.PriorityMedium,
	})
	require.NoError(t, err)
	require.Equal(t, "Task 1", tk.Title)

	teams, err := s.ListUserTeams(ctx, u1.ID)
	require.NoError(t, err)
	require.Len(t, teams, 1)
	require.Equal(t, model.RoleOwner, teams[0].Role)

	memberTeams, err := s.ListUserTeams(ctx, u2.ID)
	require.NoError(t, err)
	require.Len(t, memberTeams, 1)
	require.Equal(t, model.RoleMember, memberTeams[0].Role)

	items, total, err := s.ListTasks(ctx, dto.TaskFilter{TeamID: team.ID, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Len(t, items, 1)

	summary, err := s.TeamSummary(ctx)
	require.NoError(t, err)
	require.Len(t, summary, 1)
	require.Equal(t, 2, summary[0].MemberCount)
	require.Equal(t, 0, summary[0].DoneTasksLast7Days)

	u4, err := s.CreateUser(ctx, "admin@example.com", "hash4", "Admin")
	require.NoError(t, err)
	require.NoError(t, s.AddTeamMember(ctx, team.ID, u4.ID, model.RoleAdmin, u1.ID))
	adminRole, err := s.GetTeamMemberRole(ctx, team.ID, u4.ID)
	require.NoError(t, err)
	require.Equal(t, model.RoleAdmin, adminRole)

	// Move the task to done and verify history and summary update.
	newTitle := "Task 1 updated"
	newStatus := string(model.StatusDone)
	err = s.UpdateTask(ctx, tk.ID, map[string]any{"title": newTitle, "status": newStatus})
	require.NoError(t, err)
	err = s.AddHistory(ctx, tk.ID, u1.ID, "title", "Task 1", newTitle)
	require.NoError(t, err)
	err = s.AddHistory(ctx, tk.ID, u1.ID, "status", string(model.StatusTodo), newStatus)
	require.NoError(t, err)
	updated, err := s.GetTaskByID(ctx, tk.ID)
	require.NoError(t, err)
	require.Equal(t, newTitle, updated.Title)
	require.Equal(t, model.StatusDone, updated.Status)

	history, err := s.ListTaskHistory(ctx, tk.ID)
	require.NoError(t, err)
	require.Len(t, history, 2)

	require.NoError(t, s.AddHistory(ctx, tk.ID, u1.ID, "empty_values", "", ""))

	doneItems, total, err := s.ListTasks(ctx, dto.TaskFilter{
		TeamID:     team.ID,
		Status:     string(model.StatusDone),
		AssigneeID: &u2.ID,
		Page:       1,
		PageSize:   20,
	})
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Len(t, doneItems, 1)

	summary, err = s.TeamSummary(ctx)
	require.NoError(t, err)
	require.Len(t, summary, 1)
	require.Equal(t, 1, summary[0].DoneTasksLast7Days)

	top, err := s.TopCreators(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, top)
	require.Equal(t, u1.ID, top[0].UserID)
	require.Equal(t, 1, top[0].CreatedTasks)
	require.Equal(t, 1, top[0].Rank)

	comment, err := s.CreateComment(ctx, tk.ID, u2.ID, "Looks good")
	require.NoError(t, err)
	require.Equal(t, tk.ID, comment.TaskID)

	// Create an orphan task by bypassing service validation so the report has data.
	u3, err := s.CreateUser(ctx, "orphan@example.com", "hash3", "Orphan")
	require.NoError(t, err)
	_, err = database.ExecContext(ctx, `
		INSERT INTO tasks(team_id, created_by, assignee_id, title, description, status, priority)
		VALUES (?,?,?,?,?,?,?)`, team.ID, u1.ID, u3.ID, "Orphan task", "", string(model.StatusTodo), string(model.PriorityMedium))
	require.NoError(t, err)

	orphan, err := s.OrphanTasks(ctx)
	require.NoError(t, err)
	require.Len(t, orphan, 1)
	require.Equal(t, u3.ID, *orphan[0].AssigneeID)

	// Store-level error paths and helpers.
	_, err = s.AcceptInvite(ctx, invite.Token, u1.ID)
	require.Error(t, err)

	role, err := s.GetTeamMemberRole(ctx, team.ID, u2.ID)
	require.NoError(t, err)
	require.Equal(t, model.RoleMember, role)

	admin, err := s.IsTeamAdmin(ctx, team.ID, u1.ID)
	require.NoError(t, err)
	require.True(t, admin)

	member, err := s.IsTeamMember(ctx, team.ID, u3.ID)
	require.NoError(t, err)
	require.False(t, member)
}
