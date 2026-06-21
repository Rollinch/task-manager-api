# Task Manager API

REST API для управления задачами в командах.

## Возможности

- Регистрация и JWT-аутентификация
- Команды и роли `owner/admin/member`
- Создание и обновление задач с историей изменений
- Комментарии к задачам
- Redis-кэш списка задач команды (TTL 5 минут)
- Сложные SQL-запросы для отчётов
- Rate limiting 100 запросов/мин на пользователя
- Circuit breaker для mock email service
- Prometheus-метрики
- Graceful shutdown
- Docker + Docker Compose
- Unit и integration tests с MySQL Testcontainers

## Запуск

```bash
docker compose up --build
```

Сервис будет доступен на `http://localhost:8080`.

## Полезные эндпоинты

- `GET /healthz`
- `GET /metrics`
- `POST /api/v1/register`
- `POST /api/v1/login`
- `POST /api/v1/teams`
- `GET /api/v1/teams`
- `POST /api/v1/teams/{id}/invite`
- `POST /api/v1/invites/{token}/accept`
- `POST /api/v1/tasks`
- `GET /api/v1/tasks?team_id=1&status=todo&assignee_id=5&page=1&page_size=20`
- `PUT /api/v1/tasks/{id}`
- `GET /api/v1/tasks/{id}/history`
- `GET /api/v1/reports/teams-summary`
- `GET /api/v1/reports/top-creators`
- `GET /api/v1/reports/orphan-tasks`

## Тесты

```bash
go test ./...
```
