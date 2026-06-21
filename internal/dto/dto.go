package dto

type RegisterRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
}

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type AuthResponse struct {
	Token string `json:"token"`
}

type CreateTeamRequest struct {
	Name string `json:"name"`
}

type InviteRequest struct {
	Email string `json:"email"`
}

type CreateTaskRequest struct {
	TeamID      uint64  `json:"team_id"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	AssigneeID  *uint64 `json:"assignee_id"`
	Status      string  `json:"status"`
	Priority    string  `json:"priority"`
}

type UpdateTaskRequest struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
	AssigneeID  *uint64 `json:"assignee_id"`
	Status      *string `json:"status"`
	Priority    *string `json:"priority"`
}

type TaskFilter struct {
	TeamID     uint64
	Status     string
	AssigneeID *uint64
	Page       int
	PageSize   int
}

type ListResponse[T any] struct {
	Items []T `json:"items"`
	Page  int `json:"page"`
	Size  int `json:"size"`
}

type CreateCommentRequest struct {
	Body string `json:"body"`
}
