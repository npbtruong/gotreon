package repository

import (
	"gorm.io/gorm"

	"github.com/npbtruong/gotreon/internal/domain"
)

// Store gives access to every table and to the named queries.
type Store struct {
	db *gorm.DB

	Users           Repo[domain.User]
	Identities      Repo[domain.UserIdentity]
	Sessions        Repo[domain.Session]
	AuthTokens      Repo[domain.AuthToken]
	UserBlocks      Repo[domain.UserBlock]
	Addresses       Repo[domain.Address]
	PrivacyRequests Repo[domain.PrivacyRequest]

	Creators        Repo[domain.Creator]
	CreatorLinks    Repo[domain.CreatorLink]
	Team            Repo[domain.CreatorTeamMember]
	Categories      Repo[domain.Category]
	Recommendations Repo[domain.CreatorRecommendation]
	Goals           Repo[domain.Goal]
	Milestones      Repo[domain.Milestone]
	Verifications   Repo[domain.Verification]
	Referrals       Repo[domain.Referral]

	Tiers          Repo[domain.Tier]
	Benefits       Repo[domain.Benefit]
	Deliveries     Repo[domain.BenefitDelivery]
	Memberships    Repo[domain.Membership]
	MemberEvents   Repo[domain.MembershipEvent]
	ExitSurveys    Repo[domain.ExitSurvey]
	Segments       Repo[domain.Segment]
	Promotions     Repo[domain.Promotion]
	Redemptions    Repo[domain.PromotionRedemption]
	Gifts          Repo[domain.Gift]
	Automations    Repo[domain.Automation]
	AutomationRuns Repo[domain.AutomationRun]

	Posts           Repo[domain.Post]
	PostMedia       Repo[domain.PostMedia]
	Collaborators   Repo[domain.PostCollaborator]
	Tags            Repo[domain.Tag]
	Media           Repo[domain.Media]
	Collections     Repo[domain.Collection]
	CollectionPosts Repo[domain.CollectionPost]
	Polls           Repo[domain.Poll]
	PollOptions     Repo[domain.PollOption]
	PollVotes       Repo[domain.PollVote]
	Lives           Repo[domain.Livestream]
	LiveQuestions   Repo[domain.LiveQuestion]
	LiveVotes       Repo[domain.LiveQuestionVote]
	Comments        Repo[domain.Comment]
	Likes           Repo[domain.Like]
	Bookmarks       Repo[domain.Bookmark]
	Boosts          Repo[domain.Boost]
	PageViews       Repo[domain.PageView]
	Progress        Repo[domain.Progress]
	Niches          Repo[domain.Niche]
	NicheMembers    Repo[domain.NicheMember]

	Conversations Repo[domain.Conversation]
	Messages      Repo[domain.Message]
	Broadcasts    Repo[domain.Broadcast]
	Chats         Repo[domain.Chat]
	ChatMessages  Repo[domain.ChatMessage]
	ChatReactions Repo[domain.ChatReaction]
	ChatReads     Repo[domain.ChatRead]
	ChatBans      Repo[domain.ChatBan]
	Notifications Repo[domain.Notification]

	Products       Repo[domain.Product]
	Purchases      Repo[domain.Purchase]
	PaymentMethods Repo[domain.PaymentMethod]
	Payments       Repo[domain.Payment]
	Checkouts      Repo[domain.Checkout]
	Refunds        Repo[domain.Refund]
	Disputes       Repo[domain.Dispute]
	Ledger         Repo[domain.LedgerEntry]
	PayoutMethods  Repo[domain.PayoutMethod]
	Payouts        Repo[domain.Payout]
	Plans          Repo[domain.Plan]
	TaxRates       Repo[domain.TaxRate]
	Currencies     Repo[domain.Currency]

	StaffRoles     Repo[domain.StaffRole]
	AuditLogs      Repo[domain.AuditLog]
	Reports        Repo[domain.Report]
	Strikes        Repo[domain.Strike]
	BlockedTerms   Repo[domain.BlockedTerm]
	Tickets        Repo[domain.SupportTicket]
	TicketMessages Repo[domain.TicketMessage]

	Settings       Repo[domain.Setting]
	Flags          Repo[domain.FeatureFlag]
	Articles       Repo[domain.Article]
	Announcements  Repo[domain.Announcement]
	EmailTemplates Repo[domain.EmailTemplate]
	Emails         Repo[domain.Email]
	JobRuns        Repo[domain.JobRun]

	OAuthClients   Repo[domain.OAuthClient]
	OAuthCodes     Repo[domain.OAuthCode]
	APITokens      Repo[domain.APIToken]
	Webhooks       Repo[domain.Webhook]
	HookDeliveries Repo[domain.WebhookDelivery]
	FeedTokens     Repo[domain.FeedToken]
}

func New(db *gorm.DB) *Store {
	return &Store{
		db: db,

		Users:           Repo[domain.User]{db},
		Identities:      Repo[domain.UserIdentity]{db},
		Sessions:        Repo[domain.Session]{db},
		AuthTokens:      Repo[domain.AuthToken]{db},
		UserBlocks:      Repo[domain.UserBlock]{db},
		Addresses:       Repo[domain.Address]{db},
		PrivacyRequests: Repo[domain.PrivacyRequest]{db},

		Creators:        Repo[domain.Creator]{db},
		CreatorLinks:    Repo[domain.CreatorLink]{db},
		Team:            Repo[domain.CreatorTeamMember]{db},
		Categories:      Repo[domain.Category]{db},
		Recommendations: Repo[domain.CreatorRecommendation]{db},
		Goals:           Repo[domain.Goal]{db},
		Milestones:      Repo[domain.Milestone]{db},
		Verifications:   Repo[domain.Verification]{db},
		Referrals:       Repo[domain.Referral]{db},

		Tiers:          Repo[domain.Tier]{db},
		Benefits:       Repo[domain.Benefit]{db},
		Deliveries:     Repo[domain.BenefitDelivery]{db},
		Memberships:    Repo[domain.Membership]{db},
		MemberEvents:   Repo[domain.MembershipEvent]{db},
		ExitSurveys:    Repo[domain.ExitSurvey]{db},
		Segments:       Repo[domain.Segment]{db},
		Promotions:     Repo[domain.Promotion]{db},
		Redemptions:    Repo[domain.PromotionRedemption]{db},
		Gifts:          Repo[domain.Gift]{db},
		Automations:    Repo[domain.Automation]{db},
		AutomationRuns: Repo[domain.AutomationRun]{db},

		Posts:           Repo[domain.Post]{db},
		PostMedia:       Repo[domain.PostMedia]{db},
		Collaborators:   Repo[domain.PostCollaborator]{db},
		Tags:            Repo[domain.Tag]{db},
		Media:           Repo[domain.Media]{db},
		Collections:     Repo[domain.Collection]{db},
		CollectionPosts: Repo[domain.CollectionPost]{db},
		Polls:           Repo[domain.Poll]{db},
		PollOptions:     Repo[domain.PollOption]{db},
		PollVotes:       Repo[domain.PollVote]{db},
		Lives:           Repo[domain.Livestream]{db},
		LiveQuestions:   Repo[domain.LiveQuestion]{db},
		LiveVotes:       Repo[domain.LiveQuestionVote]{db},
		Comments:        Repo[domain.Comment]{db},
		Likes:           Repo[domain.Like]{db},
		Bookmarks:       Repo[domain.Bookmark]{db},
		Boosts:          Repo[domain.Boost]{db},
		PageViews:       Repo[domain.PageView]{db},
		Progress:        Repo[domain.Progress]{db},
		Niches:          Repo[domain.Niche]{db},
		NicheMembers:    Repo[domain.NicheMember]{db},

		Conversations: Repo[domain.Conversation]{db},
		Messages:      Repo[domain.Message]{db},
		Broadcasts:    Repo[domain.Broadcast]{db},
		Chats:         Repo[domain.Chat]{db},
		ChatMessages:  Repo[domain.ChatMessage]{db},
		ChatReactions: Repo[domain.ChatReaction]{db},
		ChatReads:     Repo[domain.ChatRead]{db},
		ChatBans:      Repo[domain.ChatBan]{db},
		Notifications: Repo[domain.Notification]{db},

		Products:       Repo[domain.Product]{db},
		Purchases:      Repo[domain.Purchase]{db},
		PaymentMethods: Repo[domain.PaymentMethod]{db},
		Payments:       Repo[domain.Payment]{db},
		Checkouts:      Repo[domain.Checkout]{db},
		Refunds:        Repo[domain.Refund]{db},
		Disputes:       Repo[domain.Dispute]{db},
		Ledger:         Repo[domain.LedgerEntry]{db},
		PayoutMethods:  Repo[domain.PayoutMethod]{db},
		Payouts:        Repo[domain.Payout]{db},
		Plans:          Repo[domain.Plan]{db},
		TaxRates:       Repo[domain.TaxRate]{db},
		Currencies:     Repo[domain.Currency]{db},

		StaffRoles:     Repo[domain.StaffRole]{db},
		AuditLogs:      Repo[domain.AuditLog]{db},
		Reports:        Repo[domain.Report]{db},
		Strikes:        Repo[domain.Strike]{db},
		BlockedTerms:   Repo[domain.BlockedTerm]{db},
		Tickets:        Repo[domain.SupportTicket]{db},
		TicketMessages: Repo[domain.TicketMessage]{db},

		Settings:       Repo[domain.Setting]{db},
		Flags:          Repo[domain.FeatureFlag]{db},
		Articles:       Repo[domain.Article]{db},
		Announcements:  Repo[domain.Announcement]{db},
		EmailTemplates: Repo[domain.EmailTemplate]{db},
		Emails:         Repo[domain.Email]{db},
		JobRuns:        Repo[domain.JobRun]{db},

		OAuthClients:   Repo[domain.OAuthClient]{db},
		OAuthCodes:     Repo[domain.OAuthCode]{db},
		APITokens:      Repo[domain.APIToken]{db},
		Webhooks:       Repo[domain.Webhook]{db},
		HookDeliveries: Repo[domain.WebhookDelivery]{db},
		FeedTokens:     Repo[domain.FeedToken]{db},
	}
}
