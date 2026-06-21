package web

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"task-manager-api/internal/auth"
	"task-manager-api/internal/dto"
	"task-manager-api/internal/email"
	"task-manager-api/internal/model"
	"task-manager-api/internal/service"
	"task-manager-api/internal/store"

	_ "github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/require"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mysql"
)

func TestWebHelpersAndErrorBranches(t *testing.T) {
	t.Run("write helpers", func(t *testing.T) {
		rec := httptest.NewRecorder()
		writeJSON(rec, http.StatusCreated, map[string]string{"ok": "1"})
		require.Equal(t, http.StatusCreated, rec.Code)
		require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
		require.Contains(t, rec.Body.String(), `"ok":"1"`)

		rec = httptest.NewRecorder()
		writeErr(rec, http.StatusBadRequest, fmt.Errorf("boom"))
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Contains(t, rec.Body.String(), `"error":"boom"`)

		rec = httptest.NewRecorder()
		writeSvcErr(rec, service.ErrBadRequest)
		require.Equal(t, http.StatusBadRequest, rec.Code)

		rec = httptest.NewRecorder()
		writeSvcErr(rec, service.ErrUnauthorized)
		require.Equal(t, http.StatusUnauthorized, rec.Code)

		rec = httptest.NewRecorder()
		writeSvcErr(rec, service.ErrForbidden)
		require.Equal(t, http.StatusForbidden, rec.Code)

		rec = httptest.NewRecorder()
		writeSvcErr(rec, service.ErrNotFound)
		require.Equal(t, http.StatusNotFound, rec.Code)

		rec = httptest.NewRecorder()
		writeSvcErr(rec, fmt.Errorf("other"))
		require.Equal(t, http.StatusInternalServerError, rec.Code)
	})

	t.Run("metrics middleware records error", func(t *testing.T) {
		before := httptest.NewRecorder()
		_ = before
		h := MetricsMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "fail", http.StatusInternalServerError)
		}))
		req := httptest.NewRequest(http.MethodGet, "/metrics-test", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		require.Equal(t, http.StatusInternalServerError, rec.Code)
		require.Contains(t, rec.Body.String(), "fail")
	})

	t.Run("auth middleware branches", func(t *testing.T) {
		authSvc := auth.New("secret", time.Hour)
		token, err := authSvc.GenerateToken(7, "user@example.com")
		require.NoError(t, err)

		handler := AuthMiddleware(authSvc)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			uid, ok := UserIDFromContext(r.Context())
			require.True(t, ok)
			require.EqualValues(t, 7, uid)
			w.WriteHeader(http.StatusTeapot)
		}))

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusUnauthorized, rec.Code)

		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("Authorization", "Bearer invalid")
		handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusUnauthorized, rec.Code)

		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, "/x", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusTeapot, rec.Code)
	})

	t.Run("rate limiter headers and realip", func(t *testing.T) {
		rl := NewRateLimiter(1, time.Hour)
		h := RateLimitMiddleware(rl)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.RemoteAddr = "198.51.100.2:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, "anon:198.51.100.2", rec.Header().Get("X-RateLimit-Key"))
		require.Equal(t, "100/min", rec.Header().Get("X-RateLimit-Policy"))
		require.Equal(t, "198.51.100.2", RealIP(req))
	})
}

func TestRouterEndToEnd(t *testing.T) {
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

	emailSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/send", r.URL.Path)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer emailSrv.Close()

	svc := service.New(st, nil, authSvc, email.New(emailSrv.URL, time.Second))
	api := New(svc, authSvc)
	ts := httptest.NewServer(api.Router())
	defer ts.Close()

	post := func(path string, token string, body any) (*http.Response, []byte) {
		var rd io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			require.NoError(t, err)
			rd = bytes.NewReader(b)
		}
		req, err := http.NewRequest(http.MethodPost, ts.URL+path, rd)
		require.NoError(t, err)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		_ = resp.Body.Close()
		return resp, data
	}

	get := func(path string, token string) (*http.Response, []byte) {
		req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		require.NoError(t, err)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		_ = resp.Body.Close()
		return resp, data
	}

	put := func(path string, token string, body any) (*http.Response, []byte) {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		req, err := http.NewRequest(http.MethodPut, ts.URL+path, bytes.NewReader(b))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		_ = resp.Body.Close()
		return resp, data
	}

	rawPost := func(path string, token string, body string) (*http.Response, []byte) {
		req, err := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		_ = resp.Body.Close()
		return resp, data
	}

	// unauthorized branch
	resp, _ := get("/api/v1/teams", "")
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	// invalid json branch for error metrics
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/register", strings.NewReader("{"))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(req)
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	_ = resp.Body.Close()

	resp, data := post("/api/v1/register", "", dto.RegisterRequest{Email: "test1@example.com", Password: "Pass12345", Name: "Test User 1"})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var u1 model.User
	require.NoError(t, json.Unmarshal(data, &u1))

	resp, data = rawPost("/api/v1/login", "", "{")
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)

	resp, data = post("/api/v1/login", "", dto.LoginRequest{Email: u1.Email, Password: "Pass12345"})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var authResp dto.AuthResponse
	require.NoError(t, json.Unmarshal(data, &authResp))
	token1 := authResp.Token

	resp, data = rawPost("/api/v1/teams", token1, "{")
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)

	resp, data = post("/api/v1/teams", token1, dto.CreateTeamRequest{Name: "Backend Team"})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var team model.Team
	require.NoError(t, json.Unmarshal(data, &team))

	resp, data = get("/api/v1/teams", token1)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var myTeams []model.Team
	require.NoError(t, json.Unmarshal(data, &myTeams))
	require.Len(t, myTeams, 1)
	require.Equal(t, model.RoleOwner, myTeams[0].Role)

	resp, data = post("/api/v1/register", "", dto.RegisterRequest{Email: "test2@example.com", Password: "Pass12345", Name: "Test User 2"})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var u2 model.User
	require.NoError(t, json.Unmarshal(data, &u2))

	resp, data = post("/api/v1/login", "", dto.LoginRequest{Email: u2.Email, Password: "Pass12345"})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.NoError(t, json.Unmarshal(data, &authResp))
	token2 := authResp.Token

	resp, data = rawPost(fmt.Sprintf("/api/v1/teams/%d/invite", team.ID), token1, "{")
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)

	resp, data = post(fmt.Sprintf("/api/v1/teams/%d/invite", team.ID), token1, dto.InviteRequest{Email: u2.Email})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var invite model.Invite
	require.NoError(t, json.Unmarshal(data, &invite))
	require.NotEmpty(t, invite.Token)

	resp, data = post(fmt.Sprintf("/api/v1/invites/%s/accept", invite.Token), token2, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.NoError(t, json.Unmarshal(data, &invite))
	require.Equal(t, "accepted", invite.Status)

	resp, data = get("/api/v1/teams", token2)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.NoError(t, json.Unmarshal(data, &myTeams))
	require.Len(t, myTeams, 1)
	require.Equal(t, model.RoleMember, myTeams[0].Role)

	resp, data = rawPost("/api/v1/tasks", token1, "{")
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)

	resp, data = post("/api/v1/tasks", token1, dto.CreateTaskRequest{TeamID: team.ID, Title: "Fix login bug", Description: "JWT refresh issue", AssigneeID: &u2.ID, Status: string(model.StatusTodo), Priority: string(model.PriorityMedium)})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var task model.Task
	require.NoError(t, json.Unmarshal(data, &task))

	resp, data = get(fmt.Sprintf("/api/v1/tasks?team_id=%d&status=todo&assignee_id=%d&page=1&page_size=20", team.ID, u2.ID), token1)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var listResp struct {
		Items []model.Task `json:"items"`
		Total int          `json:"total"`
		Page  int          `json:"page"`
		Size  int          `json:"size"`
	}
	require.NoError(t, json.Unmarshal(data, &listResp))
	require.Len(t, listResp.Items, 1)
	require.Equal(t, 1, listResp.Total)

	resp, data = rawPost("/api/v1/tasks/1", token1, "{")
	require.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)

	resp, data = rawPost("/api/v1/tasks/1/comments", token1, "{")
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)

	resp, data = put("/api/v1/tasks/1", token1, dto.UpdateTaskRequest{Status: ptrString(string(model.StatusDone)), Title: ptrString("Fix login bug")})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.NoError(t, json.Unmarshal(data, &task))
	require.Equal(t, model.StatusDone, task.Status)

	resp, data = get("/api/v1/tasks/1/history", token1)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var history []model.TaskHistory
	require.NoError(t, json.Unmarshal(data, &history))
	require.NotEmpty(t, history)

	resp, data = post("/api/v1/tasks/1/comments", token2, dto.CreateCommentRequest{Body: "Looks good"})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var comment model.TaskComment
	require.NoError(t, json.Unmarshal(data, &comment))
	require.Equal(t, task.ID, comment.TaskID)

	resp, data = get("/api/v1/reports/teams-summary", token1)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var summary []struct {
		TeamID             uint64 `json:"team_id"`
		TeamName           string `json:"team_name"`
		MemberCount        int    `json:"member_count"`
		DoneTasksLast7Days int    `json:"done_tasks_last_7_days"`
	}
	require.NoError(t, json.Unmarshal(data, &summary))
	require.NotEmpty(t, summary)
	require.Equal(t, 2, summary[0].MemberCount)
	require.Equal(t, 1, summary[0].DoneTasksLast7Days)

	resp, data = get("/api/v1/reports/top-creators", token1)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var top []struct {
		TeamID       uint64 `json:"team_id"`
		UserID       uint64 `json:"user_id"`
		CreatedTasks int    `json:"created_tasks"`
		Rank         int    `json:"rank"`
	}
	require.NoError(t, json.Unmarshal(data, &top))
	require.NotEmpty(t, top)
	require.Equal(t, u1.ID, top[0].UserID)

	resp, data = get("/api/v1/reports/orphan-tasks", token1)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "[]\n", string(data))

	resp, data = get("/healthz", "")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Contains(t, string(data), `"status":"ok"`)

	resp, data = get("/metrics", "")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Contains(t, string(data), "task_api_requests_total")
	require.Contains(t, string(data), "task_api_request_errors_total")
}

func ptrString(v string) *string { return &v }
