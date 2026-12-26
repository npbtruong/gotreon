package service_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/testkit"
)

func TestWebhookSendsSignedJSON(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, _ := k.Creator("Lan")
	var header http.Header
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		header = r.Header
		body, _ = io.ReadAll(r.Body)
	}))
	defer srv.Close()
	secret, err := k.Developer.SaveWebhook(ctx, c.ID, 0, srv.URL, []string{domain.HookPostPublish}, true)
	testkit.Must(t, err)
	testkit.Must(t, k.Developer.Dispatch(ctx, c.ID, domain.HookPostPublish, map[string]any{"title": "Mẻ nung đầu"}))
	testkit.Must(t, k.Developer.Dispatch(ctx, c.ID, domain.HookSale, nil)) // not subscribed
	n, err := k.Developer.DeliverWebhooks(ctx)
	testkit.Must(t, err)
	eq(t, "deliveries", n, 1)

	var got struct {
		Event string
		Data  map[string]string
	}
	testkit.Must(t, json.Unmarshal(body, &got))
	eq(t, "event", got.Event, domain.HookPostPublish)
	eq(t, "title", got.Data["title"], "Mẻ nung đầu")
	stamp, signature, _ := strings.Cut(strings.TrimPrefix(header.Get("X-Gotreon-Signature"), "t="), ",v1=")
	eq(t, "signature", signature, security.HMAC(secret, stamp+"."+string(body)))
}
