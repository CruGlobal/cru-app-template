package web

import (
	"errors"
	"net/http"
	"time"

	"__CRU_GO_MODULE__/internal/model"
	"__CRU_GO_MODULE__/internal/tasks"
	"__CRU_GO_MODULE__/internal/web/views"
)

// home is GET /: the task list.
func (a *App) home(c *Ctx) (Response, error) {
	list, err := a.tasks.List(c.Context())
	if err != nil {
		return Response{}, err
	}
	return Page(views.Home(views.HomePage{Layout: c.Layout("Tasks"), Tasks: list, Summary: a.taskSummary(list)})), nil
}

// taskShow is GET /tasks/{id}.
func (a *App) taskShow(c *Ctx) (Response, error) {
	task, err := a.loadTask(c)
	if err != nil {
		return Response{}, err
	}
	return Page(views.Task(views.TaskPage{Layout: c.Layout(task.Title), Task: task})), nil
}

// taskCreate is POST /tasks.
func (a *App) taskCreate(c *Ctx) (Response, error) {
	form, err := c.Form()
	if err != nil {
		return Response{}, err
	}
	task, err := a.tasks.Create(c.Context(), form.Get("title"))
	if errors.Is(err, tasks.ErrBlankTitle) {
		c.Flash(views.FlashAlert, "A task needs a title.")
		return Redirect("/"), nil
	}
	if err != nil {
		return Response{}, err
	}
	c.Flash(views.FlashNotice, "Task added.")
	return Redirect(views.TaskPath(task.ID)), nil
}

// taskComplete is POST /tasks/{id}/complete, the status change. Losing a
// race (someone else finished the task first) is not an error page: the
// person lands on the task with a message saying so.
func (a *App) taskComplete(c *Ctx) (Response, error) {
	id, err := c.PathID("id")
	if err != nil {
		return Response{}, err
	}
	_, err = a.tasks.Complete(c.Context(), id)
	switch {
	case errors.Is(err, tasks.ErrNotFound):
		return Response{}, NotFound()
	case errors.Is(err, tasks.ErrNotOpen):
		c.Flash(views.FlashAlert, "This task was already done.")
	case err != nil:
		return Response{}, err
	default:
		c.Flash(views.FlashNotice, "Task marked done.")
	}
	return Redirect(views.TaskPath(id)), nil
}

func (a *App) loadTask(c *Ctx) (model.Task, error) {
	id, err := c.PathID("id")
	if err != nil {
		return model.Task{}, err
	}
	task, err := a.tasks.Get(c.Context(), id)
	if errors.Is(err, tasks.ErrNotFound) {
		return model.Task{}, NotFound()
	}
	return task, err
}

// taskJSON is one task in GET /api/tasks (schema Task in api/openapi.yaml).
type taskJSON struct {
	ID          int64        `json:"id"`
	Title       string       `json:"title"`
	Status      model.Status `json:"status"`
	CreatedAt   time.Time    `json:"created_at"`
	CompletedAt *time.Time   `json:"completed_at"`
}

// apiTasks is GET /api/tasks.
func (a *App) apiTasks(c *Ctx) (Response, error) {
	list, err := a.tasks.List(c.Context())
	if err != nil {
		return Response{}, err
	}
	out := make([]taskJSON, 0, len(list))
	for _, t := range list {
		out = append(out, taskJSON{ID: t.ID, Title: t.Title, Status: t.Status, CreatedAt: t.CreatedAt, CompletedAt: t.CompletedAt})
	}
	return JSON(http.StatusOK, map[string][]taskJSON{"tasks": out}), nil
}

// serveUp is GET /up, the liveness probe every deploy is judged by. It
// answers 200 from the process alone: no database call, no session, no
// sign-in. A probe that pinged the database would turn a short database
// blip into restarted instances. serve pings the database once at start
// instead, so a wrong setting still fails the deploy.
func serveUp(w http.ResponseWriter, _ *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}
