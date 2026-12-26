// Package studio serves the workspace where creators run their page.
package studio

import (
	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
)

type Handler struct{ *httpx.App }

// Register mounts /studio. Each group requires one team capability.
func Register(r *gin.Engine, app *httpx.App) {
	h := &Handler{app}
	s := r.Group("/studio", middleware.User, middleware.Studio(app))
	s.GET("", h.H(h.overview))
	s.POST("/switch/:slug", h.H(h.switchPage))

	content := s.Group("", middleware.Cap(domain.CapContent))
	content.GET("/posts", h.H(h.posts))
	content.GET("/posts/new", h.H(h.postNew))
	content.POST("/posts", h.H(h.postSave))
	content.GET("/posts/:id/edit", h.H(h.postEdit))
	content.POST("/posts/:id/pin", h.H(h.postPin))
	content.POST("/posts/:id/duplicate", h.H(h.postDuplicate))
	content.POST("/posts/:id/delete", h.H(h.postDelete))
	content.POST("/posts/:id/clip", h.H(h.postClip))
	content.POST("/posts/:id/boost", h.H(h.postBoost))
	content.POST("/posts/import", h.H(h.importRSS))
	content.POST("/live/:id/:status", middleware.Flag(app, domain.FlagLive), h.H(h.liveStatus))
	content.GET("/collections", h.H(h.collections))
	content.POST("/collections", h.H(h.collectionSave))
	content.POST("/collections/:id/delete", h.H(h.collectionDelete))
	content.GET("/media", h.H(h.media))
	content.POST("/media", h.H(h.mediaUpload))
	content.GET("/media/pick", h.H(h.mediaPick))
	content.GET("/media/item/:id", h.H(h.mediaItem))
	content.POST("/media/:id/alt", h.H(h.mediaAlt))
	content.POST("/media/:id/captions", h.H(h.mediaCaptions))
	content.POST("/media/:id/delete", h.H(h.mediaDelete))
	content.POST("/image", h.H(h.imageUpload))
	content.GET("/collabs", h.H(h.collabs))
	content.POST("/collabs/:id/:answer", h.H(h.collabAnswer))

	community := s.Group("", middleware.Cap(domain.CapCommunity))
	community.GET("/comments", h.H(h.comments))
	community.POST("/comments/:id/:action", h.H(h.commentModerate))
	community.GET("/messages", h.H(h.messages))
	community.GET("/messages/:id", h.H(h.conversation))
	community.GET("/messages/:id/new", h.H(h.newMessages))
	community.POST("/messages/:id", h.H(h.reply))
	community.POST("/message-to/:user", h.H(h.startConversation))
	community.POST("/broadcast", h.H(h.broadcast))
	community.GET("/chats", middleware.Flag(app, domain.FlagChats), h.H(h.chats))
	community.POST("/chats", middleware.Flag(app, domain.FlagChats), h.H(h.chatSave))
	community.POST("/ban", h.H(h.ban))
	community.POST("/unban/:user", h.H(h.unban))

	audience := s.Group("", middleware.Cap(domain.CapAudience))
	audience.GET("/audience", h.H(h.audience))
	audience.GET("/audience.csv", h.H(h.audienceCSV))
	audience.GET("/audience/:id", h.H(h.member))
	audience.POST("/audience/:id/note", h.H(h.memberNote))
	audience.POST("/audience/:id/block", h.H(h.memberBlock))
	audience.POST("/segments", h.H(h.segmentSave))
	audience.POST("/segments/:id/delete", h.H(h.segmentDelete))
	audience.GET("/deliveries", h.H(h.deliveries))
	audience.GET("/deliveries.csv", h.H(h.deliveriesCSV))
	audience.POST("/deliveries", h.H(h.deliver))

	insights := s.Group("", middleware.Cap(domain.CapInsights))
	insights.GET("/insights", h.H(h.insights))

	money := s.Group("", middleware.Cap(domain.CapMoney))
	money.GET("/tiers", h.H(h.tiers))
	money.POST("/tiers", h.H(h.tierSave))
	money.POST("/tiers/:id/archive", h.H(h.tierArchive))
	money.POST("/tiers/:id/move", h.H(h.tierMove))
	money.POST("/benefits", h.H(h.benefitSave))
	money.POST("/benefits/:id/delete", h.H(h.benefitDelete))
	money.GET("/promotions", h.H(h.promotions))
	money.POST("/promotions", h.H(h.promotionSave))
	money.POST("/promotions/:id/toggle", h.H(h.promotionToggle))
	money.GET("/gifts", middleware.Flag(app, domain.FlagGifts), h.H(h.gifts))
	money.POST("/gifts", middleware.Flag(app, domain.FlagGifts), h.H(h.giftSend))
	money.GET("/automations", middleware.Flag(app, domain.FlagAutomation), h.H(h.automations))
	money.POST("/automations", middleware.Flag(app, domain.FlagAutomation), h.H(h.automationSave))
	money.POST("/automations/:id/delete", middleware.Flag(app, domain.FlagAutomation), h.H(h.automationDelete))
	money.GET("/shop", middleware.Flag(app, domain.FlagShop), h.H(h.shop))
	money.GET("/shop/new", middleware.Flag(app, domain.FlagShop), h.H(h.productForm))
	money.GET("/shop/:id", middleware.Flag(app, domain.FlagShop), h.H(h.productForm))
	money.POST("/shop", middleware.Flag(app, domain.FlagShop), h.H(h.productSave))
	money.GET("/sales", h.H(h.sales))
	money.GET("/sales.csv", h.H(h.salesCSV))
	money.POST("/sales/:id/refund", h.H(h.refund))
	money.GET("/payouts", h.H(h.payouts))
	money.POST("/payouts", h.H(h.payoutRequest))
	money.POST("/payouts/auto", h.H(h.payoutAuto))
	money.POST("/payouts/methods", h.H(h.payoutMethodAdd))
	money.POST("/payouts/methods/:id/default", h.H(h.payoutMethodDefault))
	money.POST("/payouts/methods/:id/delete", h.H(h.payoutMethodDelete))
	money.GET("/statements.csv", h.H(h.statementsCSV))
	money.POST("/verification", h.H(h.verification))

	settings := s.Group("", middleware.Cap(domain.CapSettings))
	settings.GET("/page", h.H(h.page))
	settings.POST("/page", h.H(h.pageSave))
	settings.POST("/page/image/:field", h.H(h.pageImage))
	settings.POST("/publish", h.H(h.publish))
	settings.POST("/unpublish", h.H(h.unpublish))
	settings.POST("/billing-pause", h.H(h.pauseBilling))
	settings.GET("/goals", h.H(h.goals))
	settings.POST("/goals", h.H(h.goalSave))
	settings.POST("/goals/:id/delete", h.H(h.goalDelete))
	settings.GET("/recommendations", h.H(h.recommendations))
	settings.POST("/recommendations", h.H(h.recommend))
	settings.POST("/recommendations/:id/delete", h.H(h.unrecommend))
	settings.GET("/team", h.H(h.team))
	settings.POST("/team", h.H(h.teamInvite))
	settings.POST("/team/:id/role", h.H(h.teamRole))
	settings.POST("/team/:id/delete", h.H(h.teamRemove))
	settings.GET("/settings", h.H(h.settings))
	settings.POST("/settings", h.H(h.settingsSave))
	settings.POST("/strikes/:id/appeal", h.H(h.appeal))
	settings.GET("/webhooks", h.H(h.webhooks))
	settings.POST("/webhooks", h.H(h.webhookSave))
	settings.POST("/webhooks/:id/test", h.H(h.webhookTest))
	settings.POST("/webhooks/:id/delete", h.H(h.webhookDelete))
}

// render draws a studio screen; name is both the template and the active menu item.
func render(c *httpx.Context, name, title string, d httpx.Data) error {
	if d == nil {
		d = httpx.Data{}
	}
	d["Section"], d["Title"] = name, c.T(title)
	return c.Render("studio/"+name, d)
}
