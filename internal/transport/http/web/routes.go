// Package web serves the fan-facing site: discovery, creator pages, checkout,
// community, account settings and the public files.
package web

import (
	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
)

type Handler struct{ *httpx.App }

// Register mounts the public site. The /:slug group must stay last.
func Register(r *gin.Engine, app *httpx.App) {
	h := &Handler{app}
	flag := func(key string) gin.HandlerFunc { return middleware.Flag(app, key) }

	r.GET("/", app.H(h.landing))
	r.GET("/explore", app.H(h.explore))
	r.GET("/explore/:category", app.H(h.explore))
	r.GET("/search", app.H(h.search))
	r.GET("/search/suggest", app.H(h.suggest))
	r.GET("/quips", flag(domain.FlagQuips), app.H(h.quips))
	r.GET("/pricing", app.H(h.pricing))
	r.GET("/locale/:code", app.H(h.locale))

	// Files and feeds
	r.GET("/media/:id", app.H(h.media))
	r.GET("/media/:id/poster", app.H(h.poster))
	r.GET("/media/:id/captions", app.H(h.captions))
	r.GET("/rss/:slug", app.H(h.rss))
	r.GET("/rss/:slug/episode/:id", app.H(h.episode))
	r.GET("/widget/:slug", app.H(h.widget))
	r.GET("/sitemap.xml", app.H(h.sitemap))
	r.GET("/robots.txt", app.H(h.robots))
	r.GET("/manifest.webmanifest", app.H(h.manifest))

	// Help centre and static pages
	r.GET("/help", app.H(h.help))
	r.GET("/help/:slug", app.H(h.article("help")))
	r.POST("/help/:slug/feedback", app.H(h.feedback))
	r.GET("/news", app.H(h.news))
	r.GET("/news/:slug", app.H(h.article("news")))
	for _, slug := range []string{"about", "terms", "privacy", "guidelines"} {
		r.GET("/"+slug, app.H(h.page(slug)))
	}

	h.authRoutes(r)

	// Posts: reading is open, the access policy decides what is shown.
	r.GET("/p/:id", app.H(h.post))
	r.GET("/p/:id/comments", app.H(h.comments))
	r.GET("/p/:id/live", app.H(h.liveRefresh))
	r.GET("/u/:username", app.H(h.profile))
	r.GET("/shop/:id", flag(domain.FlagShop), app.H(h.product))
	r.GET("/niches", flag(domain.FlagNiches), app.H(h.niches))
	r.GET("/niches/:slug", flag(domain.FlagNiches), app.H(h.niche))
	r.GET("/gift", app.H(h.giftForm))
	r.GET("/gift/:code", app.H(h.gift))

	me := r.Group("", middleware.User)
	me.GET("/home", app.H(h.home))
	me.GET("/library", app.H(h.library))
	me.GET("/events", app.H(h.events))
	me.GET("/create", app.H(h.createForm))
	me.POST("/create", app.H(h.create))
	me.GET("/invite/:token", app.H(h.invite))
	me.POST("/invite/:token", app.H(h.acceptInvite))

	me.POST("/p/:id/like", app.H(h.like))
	me.POST("/p/:id/save", app.H(h.save))
	me.POST("/p/:id/vote", app.H(h.vote))
	me.POST("/p/:id/progress", app.H(h.progress))
	me.POST("/p/:id/comments", app.H(h.comment))
	me.POST("/comments/:id/like", app.H(h.likeComment))
	me.POST("/comments/:id/edit", app.H(h.editComment))
	me.POST("/comments/:id/:action", app.H(h.moderateComment))
	me.GET("/p/:id/questions", app.H(h.questions))
	me.POST("/p/:id/questions", app.H(h.ask))
	me.POST("/p/:id/questions/:qid/vote", app.H(h.voteQuestion))
	me.POST("/p/:id/questions/:qid/answer", app.H(h.answerQuestion))
	me.GET("/p/:id/chat", app.H(h.liveChat))
	me.POST("/p/:id/chat", app.H(h.livePost))
	me.POST("/quips", flag(domain.FlagQuips), app.H(h.postQuip))

	me.POST("/niches", flag(domain.FlagNiches), app.H(h.proposeNiche))
	me.POST("/niches/:slug/join", flag(domain.FlagNiches), app.H(h.joinNiche))
	me.POST("/niches/:slug/remove/:id", flag(domain.FlagNiches), app.H(h.removeFromNiche))

	r.GET("/pay/:gateway/return", app.H(h.payReturn))
	h.checkoutRoutes(me)
	h.orderRoutes(me)
	h.communityRoutes(me)
	h.settingsRoutes(me)

	r.GET("/:slug", app.H(h.creator("posts")))
	r.GET("/:slug/about", app.H(h.creator("about")))
	r.GET("/:slug/membership", app.H(h.creator("membership")))
	r.GET("/:slug/collections", app.H(h.creator("collections")))
	r.GET("/:slug/collections/:id", app.H(h.creator("collection")))
	r.GET("/:slug/shop", flag(domain.FlagShop), app.H(h.creator("shop")))
	r.GET("/:slug/quips", flag(domain.FlagQuips), app.H(h.creator("quips")))
	r.GET("/:slug/podcast", app.H(h.creator("podcast")))
	r.GET("/:slug/chats", flag(domain.FlagChats), app.H(h.creator("chats")))
	r.GET("/:slug/gift", flag(domain.FlagGifts), middleware.User, app.H(h.buyGiftForm))
}
