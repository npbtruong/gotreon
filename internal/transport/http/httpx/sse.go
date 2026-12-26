package httpx

import (
	"fmt"
	"net/http"
	"time"

	"github.com/npbtruong/gotreon/internal/platform/realtime"
)

// Stream sends broker events to the browser until it disconnects. Events only say
// that something changed; the page then asks for HTML through the normal, access
// checked routes.
func (c *Context) Stream(topics ...string) error {
	h := c.Writer.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	ctl := http.NewResponseController(c.Writer)
	_ = ctl.SetWriteDeadline(time.Time{})
	events := c.App.Broker.Subscribe(c.Ctx(), topics...)
	send := func(e realtime.Event) bool {
		_, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", e.Name, e.Data)
		return err == nil && ctl.Flush() == nil
	}
	if !send(realtime.Event{Name: "ready", Data: "1"}) {
		return nil
	}
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-c.App.Closing:
			return nil
		case <-c.Ctx().Done():
			return nil
		case e, ok := <-events:
			if !ok || !send(e) {
				return nil
			}
		case <-ping.C:
			if !send(realtime.Event{Name: "ping", Data: "1"}) {
				return nil
			}
		}
	}
}
