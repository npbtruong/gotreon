package repository_test

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/testkit"
)

// Every named query must at least parse against the migrated schema.
func TestNamedQueriesMatchSchema(t *testing.T) {
	k := testkit.New(t)
	ctx, s := t.Context(), k.Deps.Store
	c, _ := k.Creator("Lan Anh", 1000)
	u := k.User("Fan", "")
	now := domain.Now()
	ago := now.AddDate(-1, 0, 0)
	check := func(name string, err error) {
		t.Helper()
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, scope := range []string{repository.FeedCreator, repository.FeedHome, repository.FeedDiscover, repository.FeedQuips, repository.FeedNiche, repository.FeedSaved, repository.FeedLiked, repository.FeedTag, repository.FeedStudio} {
		for _, viewer := range []int64{0, u.ID} {
			for _, sort := range []string{"", "oldest", "popular"} {
				_, _, err := s.PostIDs(ctx, repository.PostFilter{Scope: scope, ViewerID: viewer, CreatorID: c.ID, NicheID: 1, Sort: sort})
				check("feed "+scope, err)
			}
			_, _, err := s.PostIDs(ctx, repository.PostFilter{Scope: scope, ViewerID: viewer, CreatorID: c.ID, CollectionID: 1, CategoryID: 1, Kind: "text", Tag: "x", Query: `xin "chào* OR`, Status: "published", PaidOnly: true})
			check("filtered feed "+scope, err)
		}
	}
	for _, sort := range []string{"", "new", "trending", "similar"} {
		_, err := s.SearchCreators(ctx, repository.CreatorFilter{Query: "lan", CategoryID: 1, Featured: true, ExcludeJoined: true, ViewerID: u.ID, Sort: sort, PerPage: 5})
		check("creators "+sort, err)
	}
	for _, kind := range []string{"", "paid", "free", "trial", "gift", "retrying", "paused", "cancelling", "former", "annual", "blocked"} {
		for _, sort := range []string{"", "lifetime", "oldest", "price"} {
			_, err := s.Audience(ctx, c.ID, repository.AudienceFilter{Kind: kind, Query: "f_n%", TierID: 1, PromotionID: 1, JoinedFrom: "2026-01-01", JoinedTo: "2026-12-31", MinLifetime: 1, Sort: sort}, 1, 10)
			check("audience "+kind, err)
		}
	}
	_, err := s.AudienceAll(ctx, c.ID, repository.AudienceFilter{})
	check("AudienceAll", err)
	_, err = s.ReaderState(ctx, u.ID, []int64{1}, []int64{c.ID})
	check("ReaderState", err)
	_, err = s.BoostNames(ctx, u.ID, []int64{1})
	check("BoostNames", err)
	for _, kind := range []string{"post", "comment"} {
		_, err = s.RefreshLikes(ctx, kind, 1)
		check("RefreshLikes", err)
	}
	check("RefreshComments", s.RefreshComments(ctx, 1))
	check("RefreshPoll", s.RefreshPoll(ctx, 1))
	check("RefreshPostCount", s.RefreshPostCount(ctx, c.ID))
	check("DeletePost", s.DeletePost(ctx, 999))
	_, err = s.CollectionCounts(ctx, c.ID)
	check("CollectionCounts", err)
	_, err = s.PopularTags(ctx, 0, 5)
	check("PopularTags", err)
	_, err = s.MediaInUse(ctx, "x")
	check("MediaInUse", err)
	_, err = s.StorageUsed(ctx, c.ID)
	check("StorageUsed", err)
	_, err = s.PersonalStorage(ctx, u.ID)
	check("PersonalStorage", err)
	_, err = s.TierCounts(ctx, c.ID)
	check("TierCounts", err)
	_, err = s.DueMemberships(ctx, now, 5)
	check("DueMemberships", err)
	_, err = s.TierNames(ctx, c.ID, []int64{u.ID})
	check("TierNames", err)
	_, err = s.EligibleMembers(ctx, c.ID, 1, "2026-12")
	check("EligibleMembers", err)
	check("UnlinkBenefit", s.UnlinkBenefit(ctx, 1))
	_, err = s.QualifiedReferrals(ctx, 1, now)
	check("QualifiedReferrals", err)
	_, err = s.UnreadMessages(ctx, u.ID)
	check("UnreadMessages", err)
	_, err = s.ChatUnread(ctx, u.ID)
	check("ChatUnread", err)
	check("MarkChatRead", s.MarkChatRead(ctx, 1, u.ID, 5))
	_, err = s.Reactions(ctx, u.ID, []int64{1})
	check("Reactions", err)
	for _, kind := range []string{"post", "comment", "creator", "user", "product", "chat_message", "message"} {
		if _, err := s.ReportTarget(ctx, kind, 999); err != domain.ErrNotFound {
			t.Errorf("ReportTarget %s: %v", kind, err)
		}
		check("RemoveContent "+kind, s.RemoveContent(ctx, kind, 999))
	}
	check("PurgePersonalData", s.PurgePersonalData(ctx, 999))
	points := func(name string, f func() ([]repository.Point, error)) {
		_, err := f()
		check(name, err)
	}
	points("EarningsByMonth", func() ([]repository.Point, error) { return s.EarningsByMonth(ctx, c.ID, ago) })
	points("EarningsByTier", func() ([]repository.Point, error) { return s.EarningsByTier(ctx, c.ID, ago) })
	points("EarningsByKind", func() ([]repository.Point, error) { return s.EarningsByKind(ctx, c.ID, ago) })
	points("MemberFlow", func() ([]repository.Point, error) { return s.MemberFlow(ctx, c.ID, ago) })
	points("MembersByTier", func() ([]repository.Point, error) { return s.MembersByTier(ctx, c.ID) })
	points("ExitReasons", func() ([]repository.Point, error) { return s.ExitReasons(ctx, c.ID, ago) })
	points("ViewsByDay", func() ([]repository.Point, error) { return s.ViewsByDay(ctx, c.ID, ago) })
	points("ViewsBySource", func() ([]repository.Point, error) { return s.ViewsBySource(ctx, c.ID, ago) })
	points("PlatformRevenue", func() ([]repository.Point, error) { return s.PlatformRevenue(ctx, ago) })
	points("SignupsByMonth", func() ([]repository.Point, error) { return s.SignupsByMonth(ctx, ago) })
	points("TopCreators", func() ([]repository.Point, error) { return s.TopCreators(ctx, ago, 5) })
	points("TableSizes", func() ([]repository.Point, error) { return s.TableSizes(ctx) })
	_, err = s.MonthlyRecurring(ctx, c.ID)
	check("MonthlyRecurring", err)
	_, err = s.EarningsBetween(ctx, c.ID, ago, now)
	check("EarningsBetween", err)
	_, err = s.MemberStates(ctx, c.ID)
	check("MemberStates", err)
	_, err = s.UserCreatorBalance(ctx, u.ID)
	check("UserCreatorBalance", err)
	_, err = s.Statements(ctx, c.ID)
	check("Statements", err)
	totals, err := s.PlatformTotals(ctx, ago, ago.AddDate(-1, 0, 0))
	check("PlatformTotals", err)
	if totals.Users != 2 || totals.PublishedCreators != 1 {
		t.Errorf("totals = %+v", totals)
	}
	size, err := s.DatabaseBytes(ctx)
	check("DatabaseBytes", err)
	if size == 0 {
		t.Error("database size is zero")
	}
	_, err = s.AutomationTargets(ctx, domain.Automation{CreatorID: c.ID, Trigger: "joined_paid"}, now.Add(time.Hour))
	check("AutomationTargets", err)
}

// The migrations must contain every column of every model.
func TestMigrationsCoverModels(t *testing.T) {
	k := testkit.New(t)
	for _, m := range domain.AllModels() {
		stmt := &gorm.Statement{DB: k.DB}
		if err := stmt.Parse(m); err != nil {
			t.Fatal(err)
		}
		for _, f := range stmt.Schema.Fields {
			if !f.Creatable && !f.Updatable {
				continue // computed by a query, never stored
			}
			if f.DBName != "" && !k.DB.Migrator().HasColumn(m, f.DBName) {
				t.Errorf("missing column %s.%s: add a migration", stmt.Schema.Table, f.DBName)
			}
		}
	}
}
