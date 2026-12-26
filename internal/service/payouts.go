package service

import (
	"context"
	"slices"
	"strings"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
)

// PayoutService moves creator balances out of the platform.
type PayoutService struct {
	Deps
	notify   *NotifyService
	platform *PlatformService
}

type PayoutMethodInput struct{ Kind, Holder, Bank, Account string }

func (s *PayoutService) AddMethod(ctx context.Context, creatorID int64, in PayoutMethodInput) error {
	in.Holder, in.Account, in.Bank = strings.TrimSpace(in.Holder), strings.TrimSpace(in.Account), strings.TrimSpace(in.Bank)
	if !slices.Contains([]string{"bank", "paypal", "payoneer", "momo"}, in.Kind) || in.Holder == "" || len(in.Account) < 4 || len(in.Account) > 100 {
		return domain.Invalid("Hãy nhập đủ tên chủ tài khoản và số tài khoản")
	}
	if in.Kind == "bank" && in.Bank == "" {
		return domain.InvalidField("bank", "Hãy nhập tên ngân hàng")
	}
	n, err := s.Store.PayoutMethods.Count(ctx, repository.Where("creator_id = ?", creatorID))
	if err != nil {
		return err
	}
	return s.Store.PayoutMethods.Create(ctx, &domain.PayoutMethod{CreatorID: creatorID, Kind: in.Kind, HolderName: in.Holder, BankName: in.Bank, AccountEnc: s.Keys.Encrypt(in.Account), Last4: in.Account[len(in.Account)-4:], IsDefault: n == 0})
}

func (s *PayoutService) SetDefault(ctx context.Context, creatorID, id int64) error {
	if ok, err := s.Store.PayoutMethods.Exists(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID)); err != nil || !ok {
		return domain.ErrNotFound
	}
	_, err := s.Store.PayoutMethods.Update(ctx, map[string]any{"is_default": repository.Expr("id = ?", id)}, repository.Where("creator_id = ?", creatorID))
	return err
}

func (s *PayoutService) RemoveMethod(ctx context.Context, creatorID, id int64) error {
	// The finance team still needs the account number of a transfer under way.
	busy, err := s.Store.Payouts.Exists(ctx, repository.Where("method_id = ? AND status IN ?", id, []string{domain.PayoutRequested, domain.PayoutProcessing}))
	if err != nil {
		return err
	}
	if busy {
		return domain.Invalid("Tài khoản này đang được dùng cho một khoản rút chưa hoàn tất")
	}
	_, err = s.Store.PayoutMethods.Delete(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID))
	return err
}

func (s *PayoutService) SetAuto(ctx context.Context, creatorID int64, on bool) error {
	_, err := s.Store.Creators.Update(ctx, map[string]any{"auto_payout": on}, repository.ByID(creatorID))
	return err
}

// Request withdraws an amount (0 = everything available). The balance is read and
// debited in one write transaction, so two requests can never spend it twice.
func (s *PayoutService) Request(ctx context.Context, c *domain.Creator, amount int64, auto bool) (*domain.Payout, error) {
	if s.platform.Bool(ctx, "payout_requires_id") && !c.IsVerified {
		return nil, domain.Invalid("Hãy xác minh danh tính trước khi rút tiền")
	}
	if c.Status == domain.CreatorSuspended {
		return nil, domain.Invalid("Trang đang bị khoá nên tạm thời không thể rút tiền")
	}
	cur, err := s.Store.Currencies.Get(ctx, c.Currency)
	if err != nil {
		return nil, err
	}
	var p *domain.Payout
	err = s.Store.Tx(ctx, func(ctx context.Context) error {
		m, err := s.Store.PayoutMethods.Maybe(ctx, repository.Where("creator_id = ?", c.ID), repository.Order("is_default DESC, id DESC"))
		if err != nil {
			return err
		}
		if m == nil {
			return domain.Invalid("Hãy thêm phương thức nhận tiền trước")
		}
		available, _, err := s.Store.Balance(ctx, c.ID, domain.Now())
		if err != nil {
			return err
		}
		if amount == 0 {
			amount = available
		}
		if amount > available {
			return domain.InvalidField("amount", "Số dư khả dụng chỉ còn "+domain.FormatMoney(available, c.Currency))
		}
		if amount < cur.MinPayout {
			return domain.InvalidField("amount", "Số tiền rút tối thiểu là "+domain.FormatMoney(cur.MinPayout, c.Currency))
		}
		p = &domain.Payout{CreatorID: c.ID, Amount: amount, Currency: c.Currency, MethodID: m.ID, MethodLabel: m.Label(), Status: domain.PayoutRequested, Automatic: auto}
		if err := s.Store.Payouts.Create(ctx, p); err != nil {
			return err
		}
		return s.Store.Ledger.Create(ctx, &domain.LedgerEntry{CreatorID: c.ID, Kind: "payout", Amount: -amount, Currency: c.Currency, PayoutID: &p.ID, Description: "Rút tiền về " + m.Label(), AvailableAt: domain.Now()})
	})
	return p, err
}

// Process moves a payout forward. A failure returns the money to the balance.
func (s *PayoutService) Process(ctx context.Context, staff *domain.User, id int64, status, reference, note string) error {
	from := map[string][]string{domain.PayoutProcessing: {domain.PayoutRequested}, domain.PayoutPaid: {domain.PayoutRequested, domain.PayoutProcessing}, domain.PayoutFailed: {domain.PayoutRequested, domain.PayoutProcessing}}[status]
	if from == nil {
		return domain.ErrNotFound
	}
	if status == domain.PayoutPaid && strings.TrimSpace(reference) == "" {
		return domain.InvalidField("reference", "Hãy nhập mã giao dịch chuyển khoản")
	}
	if status == domain.PayoutFailed && strings.TrimSpace(note) == "" {
		return domain.InvalidField("note", "Hãy ghi lý do")
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		n, err := s.Store.Payouts.Update(ctx, map[string]any{"status": status, "reference": reference, "note": note, "processed_by": staff.ID, "processed_at": domain.Now()}, repository.Where("id = ? AND status IN ?", id, from))
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrConflict
		}
		p, err := s.Store.Payouts.Get(ctx, id, repository.With("Creator"))
		if err != nil {
			return err
		}
		label := map[string]string{domain.PayoutProcessing: "đang được xử lý", domain.PayoutPaid: "đã chuyển thành công", domain.PayoutFailed: "không thành công: {note}"}[status]
		if status == domain.PayoutFailed {
			if err := s.Store.Ledger.Create(ctx, &domain.LedgerEntry{CreatorID: p.CreatorID, Kind: "payout_reversal", Amount: p.Amount, Currency: p.Currency, PayoutID: &p.ID, Description: "Hoàn lại khoản rút không thành công", AvailableAt: domain.Now()}); err != nil {
				return err
			}
		}
		return s.notify.Send(ctx, Note{UserID: p.Creator.UserID, Kind: "payout", Params: map[string]string{"amount": domain.FormatMoney(p.Amount, p.Currency), "@title": label, "note": note}, URL: "/studio/payouts"})
	})
}

// AutoRequest withdraws the balance of pages with automatic payouts, monthly.
func (s *PayoutService) AutoRequest(ctx context.Context) (int, error) {
	month := domain.MonthStart(domain.Now(), 0)
	rows, err := s.Store.Creators.List(ctx, repository.Where("auto_payout = ? AND status = ? AND id NOT IN (SELECT creator_id FROM payouts WHERE automatic = 1 AND created_at >= ?)", true, domain.CreatorPublished, month))
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range rows {
		if _, err := s.Request(ctx, &rows[i], 0, true); err == nil {
			n++
		} else if _, ok := err.(*domain.ValidationError); !ok {
			return n, err
		}
	}
	return n, nil
}

// AccountNumber decrypts a payout account for the finance team.
func (s *PayoutService) AccountNumber(ctx context.Context, methodID int64) (*domain.PayoutMethod, string, error) {
	m, err := s.Store.PayoutMethods.Get(ctx, methodID)
	if err != nil {
		return nil, "", err
	}
	n, err := s.Keys.Decrypt(m.AccountEnc)
	return m, n, err
}
