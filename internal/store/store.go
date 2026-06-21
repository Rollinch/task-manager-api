package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"task-manager-api/internal/dto"
	"task-manager-api/internal/model"
)

type Store struct {
	DB *sql.DB
}

func New(db *sql.DB) *Store { return &Store{DB: db} }

func (s *Store) CreateUser(ctx context.Context, email, passwordHash, name string) (*model.User, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO users(email, password_hash, name) VALUES(?,?,?)`, email, passwordHash, name)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetUserByID(ctx, uint64(id))
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (*model.User, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id, email, password_hash, name, created_at FROM users WHERE email = ?`, email)
	var u model.User
	if err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Name, &u.CreatedAt); err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) GetUserByID(ctx context.Context, id uint64) (*model.User, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id, email, password_hash, name, created_at FROM users WHERE id = ?`, id)
	var u model.User
	if err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Name, &u.CreatedAt); err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) CreateTeam(ctx context.Context, name string, createdBy uint64) (*model.Team, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `INSERT INTO teams(name, created_by) VALUES(?,?)`, name, createdBy)
	if err != nil {
		return nil, err
	}
	tid, _ := res.LastInsertId()
	if _, err := tx.ExecContext(ctx, `INSERT INTO team_members(team_id, user_id, role, invited_by) VALUES(?,?,?,?)`, tid, createdBy, model.RoleOwner, createdBy); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetTeamByID(ctx, uint64(tid))
}

func (s *Store) GetTeamByID(ctx context.Context, id uint64) (*model.Team, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id, name, created_by, created_at FROM teams WHERE id = ?`, id)
	var t model.Team
	if err := row.Scan(&t.ID, &t.Name, &t.CreatedBy, &t.CreatedAt); err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) ListUserTeams(ctx context.Context, userID uint64) ([]model.Team, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT t.id, t.name, t.created_by, t.created_at, tm.role
		FROM teams t
		JOIN team_members tm ON tm.team_id = t.id
		WHERE tm.user_id = ?
		ORDER BY t.created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.Team, 0)
	for rows.Next() {
		var t model.Team
		if err := rows.Scan(&t.ID, &t.Name, &t.CreatedBy, &t.CreatedAt, &t.Role); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) GetTeamMemberRole(ctx context.Context, teamID, userID uint64) (model.Role, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT role FROM team_members WHERE team_id = ? AND user_id = ?`, teamID, userID)
	var role model.Role
	if err := row.Scan(&role); err != nil {
		return "", err
	}
	return role, nil
}

func (s *Store) IsTeamMember(ctx context.Context, teamID, userID uint64) (bool, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT 1 FROM team_members WHERE team_id = ? AND user_id = ?`, teamID, userID)
	var one int
	if err := row.Scan(&one); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (s *Store) IsTeamAdmin(ctx context.Context, teamID, userID uint64) (bool, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT role FROM team_members WHERE team_id = ? AND user_id = ?`, teamID, userID)
	var role string
	if err := row.Scan(&role); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return role == string(model.RoleOwner) || role == string(model.RoleAdmin), nil
}

func (s *Store) CreateInvite(ctx context.Context, teamID uint64, email string, invitedBy uint64, ttl time.Duration) (*model.Invite, error) {
	token := fmt.Sprintf("inv_%d_%d", teamID, time.Now().UnixNano())
	expiresAt := time.Now().Add(ttl)
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO team_invites(team_id, email, token, invited_by, status, expires_at)
		VALUES(?,?,?,?,?,?)`, teamID, email, token, invitedBy, "pending", expiresAt)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetInviteByID(ctx, uint64(id))
}

func (s *Store) GetInviteByID(ctx context.Context, id uint64) (*model.Invite, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id, team_id, email, token, invited_by, status, created_at, expires_at FROM team_invites WHERE id = ?`, id)
	var inv model.Invite
	if err := row.Scan(&inv.ID, &inv.TeamID, &inv.Email, &inv.Token, &inv.InvitedBy, &inv.Status, &inv.CreatedAt, &inv.ExpiresAt); err != nil {
		return nil, err
	}
	return &inv, nil
}

func (s *Store) GetInviteByToken(ctx context.Context, token string) (*model.Invite, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT id, team_id, email, token, invited_by, status, created_at, expires_at FROM team_invites WHERE token = ?`, token)
	var inv model.Invite
	if err := row.Scan(&inv.ID, &inv.TeamID, &inv.Email, &inv.Token, &inv.InvitedBy, &inv.Status, &inv.CreatedAt, &inv.ExpiresAt); err != nil {
		return nil, err
	}
	return &inv, nil
}

func (s *Store) MarkInviteStatus(ctx context.Context, token, status string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE team_invites SET status = ? WHERE token = ?`, status, token)
	return err
}

func (s *Store) AddTeamMember(ctx context.Context, teamID, userID uint64, role model.Role, invitedBy uint64) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT IGNORE INTO team_members(team_id, user_id, role, invited_by)
		VALUES(?,?,?,?)`, teamID, userID, role, invitedBy)
	return err
}

func (s *Store) AcceptInvite(ctx context.Context, token string, userID uint64) (*model.Invite, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, `
		SELECT id, team_id, email, token, invited_by, status, created_at, expires_at
		FROM team_invites
		WHERE token = ?
		FOR UPDATE`, token)
	var inv model.Invite
	if err := row.Scan(&inv.ID, &inv.TeamID, &inv.Email, &inv.Token, &inv.InvitedBy, &inv.Status, &inv.CreatedAt, &inv.ExpiresAt); err != nil {
		return nil, err
	}

	userRow := tx.QueryRowContext(ctx, `SELECT email FROM users WHERE id = ?`, userID)
	var userEmail string
	if err := userRow.Scan(&userEmail); err != nil {
		return nil, err
	}

	if !strings.EqualFold(userEmail, inv.Email) {
		return nil, fmt.Errorf("invite email mismatch")
	}
	if time.Now().After(inv.ExpiresAt) {
		return nil, fmt.Errorf("invite expired")
	}
	if inv.Status == "accepted" {
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return s.GetInviteByToken(ctx, token)
	}
	if inv.Status != "pending" && inv.Status != "sent" {
		return nil, fmt.Errorf("invite not active")
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT IGNORE INTO team_members(team_id, user_id, role, invited_by)
		VALUES(?,?,?,?)`, inv.TeamID, userID, model.RoleMember, inv.InvitedBy); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE team_invites SET status = ? WHERE token = ?`, "accepted", token); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetInviteByToken(ctx, token)
}

func (s *Store) CreateTask(ctx context.Context, task *model.Task) (*model.Task, error) {
	var assignee any = nil
	if task.AssigneeID != nil {
		assignee = *task.AssigneeID
	}
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO tasks(team_id, created_by, assignee_id, title, description, status, priority, due_date)
		VALUES(?,?,?,?,?,?,?,?)`,
		task.TeamID, task.CreatedBy, assignee, task.Title, task.Description, task.Status, task.Priority, task.DueDate)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetTaskByID(ctx, uint64(id))
}

func (s *Store) GetTaskByID(ctx context.Context, id uint64) (*model.Task, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT id, team_id, created_by, assignee_id, title, description, status, priority, due_date, created_at, updated_at
		FROM tasks WHERE id = ?`, id)
	var t model.Task
	var assignee sql.NullInt64
	var due sql.NullTime
	var desc sql.NullString
	if err := row.Scan(&t.ID, &t.TeamID, &t.CreatedBy, &assignee, &t.Title, &desc, &t.Status, &t.Priority, &due, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, err
	}
	if assignee.Valid {
		v := uint64(assignee.Int64)
		t.AssigneeID = &v
	}
	if desc.Valid {
		t.Description = desc.String
	}
	if due.Valid {
		t.DueDate = &due.Time
	}
	return &t, nil
}

func (s *Store) UpdateTask(ctx context.Context, id uint64, patch map[string]any) error {
	if len(patch) == 0 {
		return nil
	}
	set := ""
	args := []any{}
	first := true
	for k, v := range patch {
		if !first {
			set += ", "
		}
		first = false
		set += fmt.Sprintf("%s = ?", k)
		args = append(args, v)
	}
	args = append(args, id)
	_, err := s.DB.ExecContext(ctx, fmt.Sprintf(`UPDATE tasks SET %s WHERE id = ?`, set), args...)
	return err
}

func (s *Store) AddHistory(ctx context.Context, taskID, changedBy uint64, field, oldValue, newValue string) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO task_history(task_id, changed_by, field_name, old_value, new_value)
		VALUES(?,?,?,?,?)`, taskID, changedBy, field, nullIfEmpty(oldValue), nullIfEmpty(newValue))
	return err
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Store) ListTasks(ctx context.Context, f dto.TaskFilter) ([]model.Task, int, error) {
	where := "WHERE 1=1"
	args := []any{}
	if f.TeamID != 0 {
		where += " AND team_id = ?"
		args = append(args, f.TeamID)
	}
	if f.Status != "" {
		where += " AND status = ?"
		args = append(args, f.Status)
	}
	if f.AssigneeID != nil {
		where += " AND assignee_id = ?"
		args = append(args, *f.AssigneeID)
	}
	page := f.Page
	if page <= 0 {
		page = 1
	}
	pageSize := f.PageSize
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	offset := (page - 1) * pageSize
	query := fmt.Sprintf(`
		SELECT id, team_id, created_by, assignee_id, title, description, status, priority, due_date, created_at, updated_at
		FROM tasks %s ORDER BY created_at DESC LIMIT ? OFFSET ?`, where)
	dataArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := s.DB.QueryContext(ctx, query, dataArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]model.Task, 0)
	for rows.Next() {
		var t model.Task
		var assignee sql.NullInt64
		var due sql.NullTime
		var desc sql.NullString
		if err := rows.Scan(&t.ID, &t.TeamID, &t.CreatedBy, &assignee, &t.Title, &desc, &t.Status, &t.Priority, &due, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, 0, err
		}
		if assignee.Valid {
			v := uint64(assignee.Int64)
			t.AssigneeID = &v
		}
		if desc.Valid {
			t.Description = desc.String
		}
		if due.Valid {
			t.DueDate = &due.Time
		}
		items = append(items, t)
	}
	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM tasks %s`, where)
	row := s.DB.QueryRowContext(ctx, countQuery, args...)
	var total int
	if err := row.Scan(&total); err != nil {
		return nil, 0, err
	}
	return items, total, rows.Err()
}

func (s *Store) ListTaskHistory(ctx context.Context, taskID uint64) ([]model.TaskHistory, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, task_id, changed_by, field_name, old_value, new_value, changed_at
		FROM task_history WHERE task_id = ? ORDER BY changed_at DESC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.TaskHistory, 0)
	for rows.Next() {
		var h model.TaskHistory
		var oldV, newV sql.NullString
		if err := rows.Scan(&h.ID, &h.TaskID, &h.ChangedBy, &h.FieldName, &oldV, &newV, &h.ChangedAt); err != nil {
			return nil, err
		}
		if oldV.Valid {
			h.OldValue = &oldV.String
		}
		if newV.Valid {
			h.NewValue = &newV.String
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) CreateComment(ctx context.Context, taskID, userID uint64, body string) (*model.TaskComment, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO task_comments(task_id, user_id, body) VALUES(?,?,?)`, taskID, userID, body)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	row := s.DB.QueryRowContext(ctx, `SELECT id, task_id, user_id, body, created_at FROM task_comments WHERE id = ?`, id)
	var c model.TaskComment
	if err := row.Scan(&c.ID, &c.TaskID, &c.UserID, &c.Body, &c.CreatedAt); err != nil {
		return nil, err
	}
	return &c, nil
}

type TeamSummary struct {
	TeamID             uint64 `json:"team_id"`
	TeamName           string `json:"team_name"`
	MemberCount        int    `json:"member_count"`
	DoneTasksLast7Days int    `json:"done_tasks_last_7_days"`
}

func (s *Store) TeamSummary(ctx context.Context) ([]TeamSummary, error) {
	rows, err := s.DB.QueryContext(ctx, `
	SELECT
	  t.id,
	  t.name,
	  COUNT(DISTINCT tm.user_id) AS member_count,
	  COUNT(DISTINCT CASE WHEN tk.status = 'done' AND tk.updated_at >= NOW() - INTERVAL 7 DAY THEN tk.id END) AS done_tasks_last_7_days
	FROM teams t
	LEFT JOIN team_members tm ON tm.team_id = t.id
	LEFT JOIN tasks tk ON tk.team_id = t.id
	GROUP BY t.id, t.name
	ORDER BY t.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TeamSummary, 0)
	for rows.Next() {
		var r TeamSummary
		if err := rows.Scan(&r.TeamID, &r.TeamName, &r.MemberCount, &r.DoneTasksLast7Days); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type TopCreator struct {
	TeamID       uint64 `json:"team_id"`
	UserID       uint64 `json:"user_id"`
	CreatedTasks int    `json:"created_tasks"`
	Rank         int    `json:"rank"`
}

func (s *Store) TopCreators(ctx context.Context) ([]TopCreator, error) {
	rows, err := s.DB.QueryContext(ctx, `
	WITH ranked AS (
	  SELECT
	    tk.team_id,
	    tk.created_by,
	    COUNT(*) AS created_tasks,
	    ROW_NUMBER() OVER (
	      PARTITION BY tk.team_id
	      ORDER BY COUNT(*) DESC, tk.created_by
	    ) AS rn
	  FROM tasks tk
	  WHERE tk.created_at >= DATE_FORMAT(CURDATE(), '%Y-%m-01')
	    AND tk.created_at < DATE_FORMAT(CURDATE() + INTERVAL 1 MONTH, '%Y-%m-01')
	  GROUP BY tk.team_id, tk.created_by
	)
	SELECT team_id, created_by, created_tasks, rn FROM ranked WHERE rn <= 3 ORDER BY team_id, rn`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TopCreator, 0)
	for rows.Next() {
		var r TopCreator
		if err := rows.Scan(&r.TeamID, &r.UserID, &r.CreatedTasks, &r.Rank); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) OrphanTasks(ctx context.Context) ([]model.Task, error) {
	rows, err := s.DB.QueryContext(ctx, `
	SELECT tk.id, tk.team_id, tk.created_by, tk.assignee_id, tk.title, tk.description, tk.status, tk.priority, tk.due_date, tk.created_at, tk.updated_at
	FROM tasks tk
	LEFT JOIN team_members tm
	  ON tm.team_id = tk.team_id AND tm.user_id = tk.assignee_id
	WHERE tk.assignee_id IS NOT NULL
	  AND tm.user_id IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.Task, 0)
	for rows.Next() {
		var t model.Task
		var assignee sql.NullInt64
		var due sql.NullTime
		var desc sql.NullString
		if err := rows.Scan(&t.ID, &t.TeamID, &t.CreatedBy, &assignee, &t.Title, &desc, &t.Status, &t.Priority, &due, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		if assignee.Valid {
			v := uint64(assignee.Int64)
			t.AssigneeID = &v
		}
		if desc.Valid {
			t.Description = desc.String
		}
		if due.Valid {
			t.DueDate = &due.Time
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
