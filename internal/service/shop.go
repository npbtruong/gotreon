package service

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
)

// ShopService sells digital products and single posts (including live tickets).
type ShopService struct {
	Deps
	billing *BillingService
	members *MembershipService
	posts   *PostService
	promos  *PromotionService
	notify  *NotifyService
	dev     *DeveloperService
}

func (s *ShopService) List(ctx context.Context, creatorID int64, publishedOnly bool) ([]domain.Product, error) {
	return s.Store.Products.List(ctx, repository.Where("creator_id = ?", creatorID), repository.If(publishedOnly, repository.Where("status = ?", "published")), repository.With("Media", "Collection"), repository.Order("id DESC"))
}

func (s *ShopService) Get(ctx context.Context, id int64) (*domain.Product, error) {
	return s.Store.Products.Get(ctx, id, repository.With("Media", "Creator", "Collection"))
}

func (s *ShopService) Save(ctx context.Context, c *domain.Creator, p *domain.Product, mediaIDs []string) error {
	p.CreatorID, p.Title, p.Description = c.ID, strings.TrimSpace(p.Title), CleanHTML(p.Description)
	if p.Title == "" {
		return domain.InvalidField("title", "Hãy nhập tên sản phẩm")
	}
	if !slices.Contains([]string{"download", "video", "audio", "collection"}, p.Kind) {
		return domain.InvalidField("kind", "Loại sản phẩm không hợp lệ")
	}
	cur, err := s.Store.Currencies.Get(ctx, c.Currency)
	if err != nil {
		return err
	}
	if p.PriceMinor < cur.MinPrice {
		return domain.InvalidField("price", "Giá tối thiểu là "+domain.FormatMoney(cur.MinPrice, c.Currency))
	}
	if p.MemberPercent < 0 || p.MemberPercent > 90 {
		return domain.InvalidField("member_percent", "Giảm giá thành viên từ 0 đến 90%")
	}
	if p.Status != "published" {
		p.Status = "draft"
	}
	media, err := s.Store.Media.List(ctx, repository.Where("creator_id = ? AND id IN ?", c.ID, mediaIDs))
	if err != nil {
		return err
	}
	if p.Kind == "collection" {
		media = nil
		if p.CollectionID == nil {
			return domain.InvalidField("collection_id", "Chọn bộ sưu tập để bán")
		}
		if ok, err := s.Store.Collections.Exists(ctx, repository.Where("id = ? AND creator_id = ?", *p.CollectionID, c.ID)); err != nil || !ok {
			return domain.ErrNotFound
		}
	} else {
		p.CollectionID = nil
		if len(media) == 0 && p.Status == "published" {
			return domain.InvalidField("media", "Hãy tải lên ít nhất một tệp trước khi mở bán")
		}
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if p.ID == 0 {
			err = s.Store.Products.Create(ctx, p)
		} else {
			err = s.Store.Products.Save(ctx, p)
		}
		if err != nil {
			return err
		}
		return repository.ReplaceLinks(ctx, s.Store, &domain.Product{Model: domain.Model{ID: p.ID}}, "Media", media)
	})
}

// Item is something that can be bought once, priced for one buyer.
type Item struct {
	Type        string
	ID          int64
	Title       string
	CoverURL    string
	URL         string
	Creator     *domain.Creator
	Price       int64
	Discount    int64
	Tax         int64
	TaxName     string
	Total       int64
	Owned       bool
	Promotion   *domain.Promotion
	MemberPrice bool
}

// Quote prices a product or a post for a buyer.
func (s *ShopService) Quote(ctx context.Context, u *domain.User, itemType string, id int64, code string) (*Item, error) {
	it := &Item{Type: itemType, ID: id}
	memberPercent := 0
	switch itemType {
	case domain.ItemProduct:
		p, err := s.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if p.Status != "published" {
			return nil, domain.ErrNotFound
		}
		it.Title, it.CoverURL, it.Creator, it.Price, memberPercent = p.Title, p.CoverURL, p.Creator, p.PriceMinor, p.MemberPercent
		it.URL = "/shop/" + strconv.FormatInt(id, 10)
	case domain.ItemPost:
		p, err := s.posts.View(ctx, u, id)
		if err != nil {
			return nil, err
		}
		if p.PriceMinor == 0 {
			return nil, domain.ErrNotFound
		}
		it.Title, it.CoverURL, it.Creator, it.Price, it.Owned = p.Title, p.CoverURL, p.Creator, p.PriceMinor, p.CanView
		it.URL = "/p/" + strconv.FormatInt(id, 10)
	default:
		return nil, domain.ErrNotFound
	}
	if !it.Creator.IsPublished() {
		return nil, domain.ErrNotFound
	}
	if u == nil {
		it.Total = it.Price
		return it, nil
	}
	owned, err := s.Store.Purchases.Exists(ctx, repository.Where("user_id = ? AND item_type = ? AND item_id = ? AND active = ?", u.ID, itemType, id, true))
	if err != nil {
		return nil, err
	}
	it.Owned = it.Owned || owned || it.Creator.UserID == u.ID
	if memberPercent > 0 {
		m, err := s.members.Find(ctx, u.ID, it.Creator.ID)
		if err != nil {
			return nil, err
		}
		if m.HasPaidAccess() {
			it.Discount, it.MemberPrice = domain.Percent(it.Price, memberPercent), true
		}
	}
	if code != "" {
		promo, err := s.promos.Find(ctx, it.Creator.ID, u.ID, nil, "shop", code)
		if err != nil {
			return nil, err
		}
		if d := domain.Percent(it.Price, promo.PercentOff); d > it.Discount { // the better offer wins, they never stack
			it.Discount, it.Promotion, it.MemberPrice = d, promo, false
		}
	}
	net := it.Price - it.Discount
	if it.Tax, it.TaxName, err = s.billing.Tax(ctx, u.Country, net); err != nil {
		return nil, err
	}
	it.Total = net + it.Tax
	return it, nil
}

// ItemInput is what the buyer of a product or a single post chose.
type ItemInput struct {
	Type     string
	ID       int64
	Code     string
	MethodID int64
	Paid     *domain.Checkout `json:"-"` // set when a redirect provider collected the money
}

// Buy charges the buyer and grants permanent access.
func (s *ShopService) Buy(ctx context.Context, u *domain.User, in ItemInput) (*Item, error) {
	itemType, id := in.Type, in.ID
	release, err := s.billing.Lock(ctx, u.ID, itemType+strconv.FormatInt(id, 10))
	if err != nil {
		return nil, err
	}
	defer release()
	it, err := s.Quote(ctx, u, itemType, id, in.Code)
	if err != nil {
		return nil, err
	}
	if it.Owned {
		return nil, domain.Invalid("Bạn đã sở hữu nội dung này")
	}
	kind := domain.PayProduct
	if itemType == domain.ItemPost {
		kind = domain.PayPost
	}
	_, err = s.billing.Charge(ctx, ChargeInput{User: u, Creator: it.Creator, Kind: kind, Subtotal: it.Price, Discount: it.Discount, MethodID: in.MethodID, ItemID: id, Paid: in.Paid, Description: it.Title, Key: "buy-" + security.Token(12)}, func(ctx context.Context, p *domain.Payment) error {
		if _, err := s.Store.Purchases.Delete(ctx, repository.Where("user_id = ? AND item_type = ? AND item_id = ? AND active = ?", u.ID, itemType, id, false)); err != nil {
			return err // a refunded purchase can be bought again
		}
		if err := s.Store.Purchases.Create(ctx, &domain.Purchase{UserID: u.ID, CreatorID: it.Creator.ID, ItemType: itemType, ItemID: id, PaymentID: p.ID, Active: true}); err != nil {
			return err
		}
		if it.Promotion != nil {
			if err := s.promos.Redeem(ctx, it.Promotion, u.ID, it.Discount); err != nil {
				return err
			}
		}
		if itemType == domain.ItemProduct {
			if _, err := s.Store.Products.Update(ctx, map[string]any{"sales_count": repository.Expr("sales_count + 1")}, repository.ByID(id)); err != nil {
				return err
			}
		}
		amount := domain.FormatMoney(p.Total-p.Tax, p.Currency)
		if err := s.notify.Send(ctx, Note{UserID: it.Creator.UserID, ActorID: u.ID, Kind: "new_sale", Params: map[string]string{"actor": u.DisplayName, "title": it.Title, "amount": amount}, URL: "/studio/shop"}); err != nil {
			return err
		}
		return s.dev.Dispatch(ctx, it.Creator.ID, domain.HookSale, map[string]any{"title": it.Title, "member": u.DisplayName, "item_type": itemType, "item_id": id, "amount_minor": p.Total - p.Tax, "currency": p.Currency})
	})
	return it, err
}

// Owns reports whether a user may download a product.
func (s *ShopService) Owns(ctx context.Context, u *domain.User, p *domain.Product) (bool, error) {
	if u == nil {
		return false, nil
	}
	if p.Creator.UserID == u.ID {
		return true, nil
	}
	return s.Store.Purchases.Exists(ctx, repository.Where("user_id = ? AND item_type = ? AND item_id = ? AND active = ?", u.ID, domain.ItemProduct, p.ID, true))
}

// Library lists what a user bought.
func (s *ShopService) Library(ctx context.Context, u *domain.User) ([]domain.Product, []PostView, error) {
	rows, err := s.Store.Purchases.List(ctx, repository.Where("user_id = ? AND active = ?", u.ID, true), repository.Order("id DESC"))
	if err != nil {
		return nil, nil, err
	}
	var products, posts []int64
	for _, r := range rows {
		if r.ItemType == domain.ItemProduct {
			products = append(products, r.ItemID)
		} else {
			posts = append(posts, r.ItemID)
		}
	}
	items, err := s.Store.Products.List(ctx, repository.Where("id IN ?", products), repository.With("Creator", "Media"))
	if err != nil {
		return nil, nil, err
	}
	views, err := s.posts.Load(ctx, u, posts)
	return items, views, err
}

// Orders lists the one-time sales of a page.
func (s *ShopService) Orders(ctx context.Context, creatorID int64, page int) (domain.Page[domain.Payment], error) {
	return s.Store.Payments.Page(ctx, page, 25, []repository.Scope{repository.Where("creator_id = ? AND kind IN ?", creatorID, []string{domain.PayProduct, domain.PayPost})}, repository.With("User"), repository.Order("id DESC"))
}
