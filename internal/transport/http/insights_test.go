package transport_test

import (
	"strings"
	"testing"

	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/seed"
)

func TestInsightsCountFailedPaymentsAndNameTheDates(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	page := page1(t, a)
	paid := repository.Where("creator_id = ? AND kind = 'paid' AND status = 'active' AND cancel_at_end = 0 AND is_blocked = 0", page.ID)
	m, err := a.Deps.Store.Memberships.List(t.Context(), paid, repository.Limit(2))
	if err != nil || len(m) != 2 {
		t.Fatalf("%d paid members, %v", len(m), err)
	}
	before, err := a.Deps.Store.Memberships.Count(t.Context(), repository.Where("creator_id = ? AND status = 'past_due' AND cancel_at_end = 0 AND is_blocked = 0", page.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Deps.Store.Memberships.Update(t.Context(), map[string]any{"status": "past_due"}, repository.Where("id IN ?", []int64{m[0].ID, m[1].ID})); err != nil {
		t.Fatal(err)
	}
	creator := open(t, srv, seed.CreatorEmail)
	want := `Đang thử thu lại</span><strong class="stat-value">` + id(before+2) + `</strong>`
	if _, _, body := creator.get("/studio/insights"); !strings.Contains(body, want) {
		t.Errorf("the page does not show %s", want)
	}
	creator.get("/locale/en")
	if _, _, body := creator.get("/studio/insights"); !strings.Contains(body, "<th>Date</th>") || strings.Contains(body, "Duration") {
		t.Error("the tables of the charts do not name their dates in English")
	}
}
