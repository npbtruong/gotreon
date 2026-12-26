// Package httpx is the small layer every handler package shares: the application
// container, the request context, form parsing, rendering and error mapping.
package httpx

import (
	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/jobs"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/view"
)

// App gives handlers access to the services. Handlers may read through
// App.Store for simple listings; every write goes through a service.
type App struct {
	service.Deps
	*service.Services
	View    *view.Renderer
	Jobs    *jobs.Scheduler
	Closing <-chan struct{} // closed on shutdown so event streams can end
}

// Handler is a gin handler that returns an error instead of writing it.
type Handler func(c *Context) error

// H adapts a Handler. It is the single place where errors become responses.
func (a *App) H(fn Handler) gin.HandlerFunc {
	return func(g *gin.Context) {
		c := From(g)
		if err := fn(c); err != nil {
			c.Fail(err)
		}
	}
}

const contextKey = "gotreon"

// Attach creates the request context; the first middleware calls it.
func (a *App) Attach(g *gin.Context) *Context {
	c := &Context{Context: g, App: a, Locale: "vi", Zone: domain.HomeZone}
	g.Set(contextKey, c)
	return c
}

// From returns the request context.
func From(g *gin.Context) *Context { return g.MustGet(contextKey).(*Context) }
