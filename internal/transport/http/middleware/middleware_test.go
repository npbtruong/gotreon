package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestBodyIsLimitedInSizeAndTime(t *testing.T) {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.POST("/", Body, func(g *gin.Context) {
		// The deadline only works when gin passes it on to the connection.
		if err := http.NewResponseController(g.Writer).SetReadDeadline(time.Now().Add(bodyTime)); err != nil {
			t.Errorf("read deadline: %v", err)
		}
		if _, err := io.Copy(io.Discard, g.Request.Body); err != nil {
			g.Status(http.StatusRequestEntityTooLarge)
		}
	})
	srv := httptest.NewServer(r)
	defer srv.Close()
	for size, want := range map[int]int{100: 200, 5 << 20: 413} {
		res, err := http.Post(srv.URL, "application/json", strings.NewReader(strings.Repeat("x", size)))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("%d bytes = %d, want %d", size, res.StatusCode, want)
		}
	}
}
