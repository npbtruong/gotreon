// Package service implements the use cases of Gotreon. Services receive plain
// values, enforce the business rules and return domain errors. They know nothing
// about HTTP, templates or SQL.
package service

import (
	"log/slog"

	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/i18n"
	"github.com/npbtruong/gotreon/internal/platform/cache"
	"github.com/npbtruong/gotreon/internal/platform/mailer"
	"github.com/npbtruong/gotreon/internal/platform/oauth"
	"github.com/npbtruong/gotreon/internal/platform/payment"
	"github.com/npbtruong/gotreon/internal/platform/realtime"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/platform/storage"
	"github.com/npbtruong/gotreon/internal/repository"
)

// Deps are the adapters injected by the composition root (internal/app).
type Deps struct {
	Config    config.Config
	Log       *slog.Logger
	Store     *repository.Store
	Cache     cache.Store
	Broker    realtime.Broker
	Keys      *security.Keyring
	Files     storage.Storage
	Gateway   payment.Gateway   // charges saved cards
	Redirects payment.Redirects // VNPay, MoMo: the buyer pays on their page
	Mailer    mailer.Mailer
	I18n      *i18n.Catalog
	Providers []*oauth.Provider
}

// Services is the application API consumed by the HTTP handlers and the jobs.
type Services struct {
	Platform    *PlatformService
	Notify      *NotifyService
	Developer   *DeveloperService
	Media       *MediaService
	Auth        *AuthService
	Users       *UserService
	Creators    *CreatorService
	Tiers       *TierService
	Billing     *BillingService
	Checkouts   *CheckoutService
	Promotions  *PromotionService
	Memberships *MembershipService
	Posts       *PostService
	Comments    *CommentService
	Live        *LiveService
	Messages    *MessageService
	Chats       *ChatService
	Shop        *ShopService
	Niches      *NicheService
	Discovery   *DiscoveryService
	Insights    *InsightService
	Payouts     *PayoutService
	Automations *AutomationService
	Moderation  *ModerationService
	Support     *SupportService
	Admin       *AdminService
}

// New wires the services in dependency order.
func New(d Deps) *Services {
	s := &Services{}
	s.Platform = &PlatformService{Deps: d}
	s.Notify = &NotifyService{Deps: d}
	s.Developer = &DeveloperService{Deps: d}
	s.Media = &MediaService{Deps: d, platform: s.Platform}
	s.Moderation = &ModerationService{Deps: d, notify: s.Notify, platform: s.Platform}
	s.Auth = &AuthService{Deps: d, notify: s.Notify, platform: s.Platform}
	s.Users = &UserService{Deps: d, auth: s.Auth, notify: s.Notify}
	s.Creators = &CreatorService{Deps: d, notify: s.Notify, platform: s.Platform}
	s.Tiers = &TierService{Deps: d}
	s.Promotions = &PromotionService{Deps: d}
	s.Billing = &BillingService{Deps: d, notify: s.Notify, platform: s.Platform}
	s.Memberships = &MembershipService{Deps: d, billing: s.Billing, promos: s.Promotions, notify: s.Notify, dev: s.Developer, platform: s.Platform}
	s.Posts = &PostService{Deps: d, members: s.Memberships, notify: s.Notify, dev: s.Developer, media: s.Media}
	s.Comments = &CommentService{Deps: d, posts: s.Posts, notify: s.Notify, mod: s.Moderation}
	s.Live = &LiveService{Deps: d, posts: s.Posts, notify: s.Notify, mod: s.Moderation}
	s.Messages = &MessageService{Deps: d, members: s.Memberships, notify: s.Notify}
	s.Chats = &ChatService{Deps: d, members: s.Memberships, notify: s.Notify, mod: s.Moderation, posts: s.Posts}
	s.Shop = &ShopService{Deps: d, billing: s.Billing, members: s.Memberships, posts: s.Posts, promos: s.Promotions, notify: s.Notify, dev: s.Developer}
	s.Niches = &NicheService{Deps: d}
	s.Discovery = &DiscoveryService{Deps: d}
	s.Insights = &InsightService{Deps: d}
	s.Payouts = &PayoutService{Deps: d, notify: s.Notify, platform: s.Platform}
	s.Automations = &AutomationService{Deps: d, messages: s.Messages, notify: s.Notify, platform: s.Platform}
	s.Support = &SupportService{Deps: d, notify: s.Notify}
	s.Admin = &AdminService{Deps: d, auth: s.Auth, notify: s.Notify}
	s.Checkouts = &CheckoutService{Deps: d, billing: s.Billing, members: s.Memberships, shop: s.Shop, notify: s.Notify, platform: s.Platform}
	s.Billing.members = s.Memberships
	return s
}
