package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
)

// DeveloperService covers API clients, tokens and outgoing webhooks.
type DeveloperService struct{ Deps }

// --- Webhooks ---------------------------------------------------------------

// Dispatch queues an event for every matching webhook of a creator.
func (s *DeveloperService) Dispatch(ctx context.Context, creatorID int64, event string, data any) error {
	hooks, err := s.Store.Webhooks.List(ctx, repository.Where("creator_id = ? AND active = ?", creatorID, true))
	if err != nil || len(hooks) == 0 {
		return err
	}
	body, err := json.Marshal(map[string]any{"event": event, "created_at": domain.Now(), "data": data})
	if err != nil {
		return err
	}
	for _, h := range hooks {
		if !slices.Contains(h.Events, event) {
			continue
		}
		if err := s.Store.HookDeliveries.Create(ctx, &domain.WebhookDelivery{WebhookID: h.ID, Event: event, Payload: string(body), Status: "queued", NextAt: domain.Now()}); err != nil {
			return err
		}
	}
	return nil
}

var hookBackoff = []time.Duration{30 * time.Second, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 24 * time.Hour}

// DeliverWebhooks sends queued events. A hook that keeps failing is paused.
func (s *DeveloperService) DeliverWebhooks(ctx context.Context) (int, error) {
	rows, err := s.Store.HookDeliveries.List(ctx, repository.Where("status = ? AND next_at <= ?", "queued", domain.Now()), repository.With("Webhook"), repository.Order("next_at"), repository.Limit(30))
	if err != nil {
		return 0, err
	}
	client := security.PublicHTTPClient(10*time.Second, !s.Config.IsPublic())
	for _, d := range rows {
		values := map[string]any{"attempts": d.Attempts + 1}
		code, err := 0, error(nil)
		if d.Webhook == nil || !d.Webhook.Active {
			err = domain.Invalid("webhook đang tạm dừng")
		} else {
			code, err = s.post(ctx, client, d)
		}
		values["code"] = code
		if err == nil {
			values["status"], values["error"] = "ok", ""
			_, _ = s.Store.Webhooks.Update(ctx, map[string]any{"failures": 0}, repository.ByID(d.WebhookID))
		} else {
			values["error"] = domain.Truncate(err.Error(), 300)
			if d.Attempts >= len(hookBackoff) || d.Webhook == nil {
				values["status"] = "failed"
			} else {
				values["next_at"] = domain.Now().Add(hookBackoff[d.Attempts])
			}
			_, _ = s.Store.Webhooks.Update(ctx, map[string]any{"failures": repository.Expr("failures + 1"), "active": repository.Expr("CASE WHEN failures >= 24 THEN 0 ELSE active END")}, repository.ByID(d.WebhookID))
		}
		if _, err := s.Store.HookDeliveries.Update(ctx, values, repository.ByID(d.ID)); err != nil {
			return 0, err
		}
	}
	return len(rows), nil
}

func (s *DeveloperService) post(ctx context.Context, client *http.Client, d domain.WebhookDelivery) (int, error) {
	body := []byte(d.Payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.Webhook.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	secret, err := s.Keys.Decrypt(d.Webhook.SecretEnc)
	if err != nil {
		return 0, err
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Gotreon-Webhooks/1.0")
	req.Header.Set("X-Gotreon-Event", d.Event)
	req.Header.Set("X-Gotreon-Delivery", strconv.FormatInt(d.ID, 10))
	req.Header.Set("X-Gotreon-Signature", "t="+ts+",v1="+security.HMAC(secret, ts+"."+string(body)))
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	if res.StatusCode >= 300 {
		return res.StatusCode, fmt.Errorf("máy chủ trả về mã %d", res.StatusCode)
	}
	return res.StatusCode, nil
}

// SaveWebhook creates or edits a webhook; the secret is returned on creation only.
func (s *DeveloperService) SaveWebhook(ctx context.Context, creatorID, id int64, target string, events []string, active bool) (secret string, err error) {
	if !security.IsHTTPURL(target) {
		return "", domain.InvalidField("url", "URL webhook không hợp lệ")
	}
	if len(events) == 0 {
		return "", domain.InvalidField("events", "Chọn ít nhất một sự kiện")
	}
	for _, e := range events {
		if !slices.ContainsFunc(domain.WebhookEvents, func(i domain.PermissionInfo) bool { return i.Key == e }) {
			return "", domain.InvalidField("events", "Sự kiện không hợp lệ")
		}
	}
	if id != 0 {
		h, err := s.Store.Webhooks.First(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID))
		if err != nil {
			return "", err
		}
		h.URL, h.Events, h.Active, h.Failures = target, events, active, 0
		return "", s.Store.Webhooks.Save(ctx, h)
	}
	secret = "whsec_" + security.Token(24)
	return secret, s.Store.Webhooks.Create(ctx, &domain.Webhook{CreatorID: creatorID, URL: target, Events: events, SecretEnc: s.Keys.Encrypt(secret), Active: true})
}

func (s *DeveloperService) DeleteWebhook(ctx context.Context, creatorID, id int64) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if ok, err := s.Store.Webhooks.Exists(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID)); err != nil || !ok {
			return domain.ErrNotFound
		}
		if _, err := s.Store.HookDeliveries.Delete(ctx, repository.Where("webhook_id = ?", id)); err != nil {
			return err
		}
		_, err := s.Store.Webhooks.Delete(ctx, repository.ByID(id))
		return err
	})
}

// TestWebhook queues a sample event.
func (s *DeveloperService) TestWebhook(ctx context.Context, creatorID, id int64) error {
	h, err := s.Store.Webhooks.First(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID))
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]any{"event": "ping", "created_at": domain.Now(), "data": map[string]any{"title": "Gotreon webhook test"}})
	return s.Store.HookDeliveries.Create(ctx, &domain.WebhookDelivery{WebhookID: h.ID, Event: "ping", Payload: string(body), Status: "queued", NextAt: domain.Now()})
}

// --- Tokens and OAuth ---------------------------------------------------------

// CleanScopes keeps the scopes that exist.
func CleanScopes(in []string) []string {
	out := []string{}
	for _, i := range domain.APIScopes {
		if slices.Contains(in, i.Key) {
			out = append(out, i.Key)
		}
	}
	return out
}

// CreateToken issues a personal access token, shown once.
func (s *DeveloperService) CreateToken(ctx context.Context, userID int64, name string, scopes []string) (string, error) {
	if name = strings.TrimSpace(name); name == "" {
		return "", domain.InvalidField("name", "Hãy đặt tên cho token")
	}
	if scopes = CleanScopes(scopes); len(scopes) == 0 {
		return "", domain.InvalidField("scopes", "Chọn ít nhất một quyền")
	}
	raw := "gtp_" + security.Token(32)
	return raw, s.Store.APITokens.Create(ctx, &domain.APIToken{UserID: userID, Name: name, Prefix: raw[:10], TokenHash: security.Hash(raw), Scopes: scopes})
}

func (s *DeveloperService) RevokeToken(ctx context.Context, userID, id int64) error {
	n, err := s.Store.APITokens.Update(ctx, map[string]any{"revoked_at": domain.Now()}, repository.Where("id = ? AND user_id = ?", id, userID))
	if err == nil && n == 0 {
		return domain.ErrNotFound
	}
	return err
}

// Authenticate resolves a bearer token.
func (s *DeveloperService) Authenticate(ctx context.Context, raw string) (*domain.APIToken, error) {
	t, err := s.Store.APITokens.First(ctx, repository.Where("token_hash = ? AND revoked_at IS NULL", security.Hash(raw)), repository.With("User"))
	if err != nil || (t.ExpiresAt != nil && t.ExpiresAt.Before(domain.Now())) || t.User == nil || t.User.Status != domain.UserActive {
		return nil, domain.ErrUnauthorized
	}
	if t.LastUsedAt == nil || time.Since(*t.LastUsedAt) > time.Minute {
		_, _ = s.Store.APITokens.Update(ctx, map[string]any{"last_used_at": domain.Now()}, repository.ByID(t.ID))
	}
	return t, nil
}

func validRedirect(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Host != "" && u.Fragment == "" && (u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))
}

// CreateClient registers an OAuth application; the secret is shown once.
func (s *DeveloperService) CreateClient(ctx context.Context, userID int64, name, description string, redirects []string) (*domain.OAuthClient, string, error) {
	if strings.TrimSpace(name) == "" {
		return nil, "", domain.InvalidField("name", "Hãy nhập tên ứng dụng")
	}
	if len(redirects) == 0 || slices.ContainsFunc(redirects, func(r string) bool { return !validRedirect(r) }) {
		return nil, "", domain.InvalidField("redirect_uris", "Redirect URI phải là https (hoặc localhost)")
	}
	secret := "gts_" + security.Token(32)
	c := &domain.OAuthClient{UserID: userID, Name: name, Description: description, ClientID: "gtc_" + security.Token(16), SecretHash: security.Hash(secret), RedirectURIs: redirects, Active: true}
	return c, secret, s.Store.OAuthClients.Create(ctx, c)
}

func (s *DeveloperService) DeleteClient(ctx context.Context, userID, id int64) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if ok, err := s.Store.OAuthClients.Exists(ctx, repository.Where("id = ? AND user_id = ?", id, userID)); err != nil || !ok {
			return domain.ErrNotFound
		}
		if _, err := s.Store.APITokens.Delete(ctx, repository.Where("client_id = ?", id)); err != nil {
			return err
		}
		if _, err := s.Store.OAuthCodes.Delete(ctx, repository.Where("client_id = ?", id)); err != nil {
			return err
		}
		_, err := s.Store.OAuthClients.Delete(ctx, repository.ByID(id))
		return err
	})
}

// Client validates the client and redirect URI of an authorization request.
func (s *DeveloperService) Client(ctx context.Context, clientID, redirect string) (*domain.OAuthClient, error) {
	c, err := s.Store.OAuthClients.First(ctx, repository.Where("client_id = ? AND active = ?", clientID, true))
	if err != nil {
		return nil, domain.Invalid("Ứng dụng không tồn tại hoặc đã bị khoá")
	}
	if !slices.Contains(c.RedirectURIs, redirect) {
		return nil, domain.Invalid("Redirect URI không khớp với ứng dụng")
	}
	return c, nil
}

// Authorize creates a one-time authorization code.
func (s *DeveloperService) Authorize(ctx context.Context, c *domain.OAuthClient, userID int64, scopes []string, redirect, challenge string) (string, error) {
	code := security.Token(32)
	return code, s.Store.OAuthCodes.Create(ctx, &domain.OAuthCode{CodeHash: security.Hash(code), ClientID: c.ID, UserID: userID, Scopes: CleanScopes(scopes),
		RedirectURI: redirect, CodeChallenge: challenge, ExpiresAt: domain.Now().Add(5 * time.Minute)})
}

type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	TokenType    string `json:"token_type"`
	Scope        string `json:"scope"`
}

const accessTTL = 30 * 24 * time.Hour

// ExchangeCode implements the authorization_code grant (PKCE supported).
func (s *DeveloperService) ExchangeCode(ctx context.Context, clientID, secret, code, redirect, verifier string) (*TokenPair, error) {
	c, err := s.authClient(ctx, clientID, secret)
	if err != nil {
		return nil, err
	}
	var pair *TokenPair
	err = s.Store.Tx(ctx, func(ctx context.Context) error {
		row, err := s.Store.OAuthCodes.First(ctx, repository.Where("code_hash = ? AND client_id = ? AND used_at IS NULL AND expires_at > ?", security.Hash(code), c.ID, domain.Now()))
		if err != nil || row.RedirectURI != redirect {
			return domain.Invalid("invalid_grant")
		}
		if row.CodeChallenge != "" {
			sum := sha256.Sum256([]byte(verifier))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != row.CodeChallenge {
				return domain.Invalid("invalid_grant")
			}
		}
		if _, err := s.Store.OAuthCodes.Update(ctx, map[string]any{"used_at": domain.Now()}, repository.ByID(row.ID)); err != nil {
			return err
		}
		pair, err = s.issue(ctx, c, row.UserID, row.Scopes)
		return err
	})
	return pair, err
}

// RefreshToken rotates a refresh token.
func (s *DeveloperService) RefreshToken(ctx context.Context, clientID, secret, refresh string) (*TokenPair, error) {
	c, err := s.authClient(ctx, clientID, secret)
	if err != nil {
		return nil, err
	}
	var pair *TokenPair
	err = s.Store.Tx(ctx, func(ctx context.Context) error {
		t, err := s.Store.APITokens.First(ctx, repository.Where("refresh_hash = ? AND client_id = ? AND revoked_at IS NULL", security.Hash(refresh), c.ID))
		if err != nil {
			return domain.Invalid("invalid_grant")
		}
		if _, err := s.Store.APITokens.Update(ctx, map[string]any{"revoked_at": domain.Now()}, repository.ByID(t.ID)); err != nil {
			return err
		}
		pair, err = s.issue(ctx, c, t.UserID, t.Scopes)
		return err
	})
	return pair, err
}

func (s *DeveloperService) authClient(ctx context.Context, id, secret string) (*domain.OAuthClient, error) {
	c, err := s.Store.OAuthClients.First(ctx, repository.Where("client_id = ? AND active = ?", id, true))
	if err != nil || c.SecretHash != security.Hash(secret) {
		return nil, domain.Invalid("invalid_client")
	}
	return c, nil
}

func (s *DeveloperService) issue(ctx context.Context, c *domain.OAuthClient, userID int64, scopes []string) (*TokenPair, error) {
	access, refresh := "gta_"+security.Token(32), "gtr_"+security.Token(32)
	exp := domain.Now().Add(accessTTL)
	err := s.Store.APITokens.Create(ctx, &domain.APIToken{UserID: userID, ClientID: &c.ID, Name: c.Name, Prefix: access[:10], TokenHash: security.Hash(access), RefreshHash: security.Hash(refresh), Scopes: scopes, ExpiresAt: &exp})
	return &TokenPair{AccessToken: access, RefreshToken: refresh, ExpiresIn: int(accessTTL.Seconds()), TokenType: "Bearer", Scope: strings.Join(scopes, " ")}, err
}
