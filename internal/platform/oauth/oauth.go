// Package oauth signs users in with external identity providers.
package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

// Profile is what the application needs from any provider.
type Profile struct {
	Subject, Email, Name string
	EmailVerified        bool
}

type Provider struct {
	Key, Label string
	Config     oauth2.Config
	ProfileURL string
	Parse      func(map[string]any) Profile
}

func (p *Provider) AuthURL(state, verifier string) string {
	return p.Config.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier))
}

// Exchange swaps the callback code for the user's profile.
func (p *Provider) Exchange(ctx context.Context, code, verifier string) (Profile, error) {
	tok, err := p.Config.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Profile{}, err
	}
	res, err := p.Config.Client(ctx, tok).Get(p.ProfileURL)
	if err != nil {
		return Profile{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Profile{}, fmt.Errorf("profile request returned %d", res.StatusCode)
	}
	var raw map[string]any
	if err := json.NewDecoder(res.Body).Decode(&raw); err != nil {
		return Profile{}, err
	}
	prof := p.Parse(raw)
	if prof.Subject == "" || prof.Email == "" {
		return Profile{}, errors.New("provider returned an incomplete profile")
	}
	return prof, nil
}

func str(m map[string]any, k string) string   { s, _ := m[k].(string); return s }
func boolean(m map[string]any, k string) bool { b, _ := m[k].(bool); return b }

func Google(id, secret, callback string) *Provider {
	return &Provider{Key: "google", Label: "Google", ProfileURL: "https://openidconnect.googleapis.com/v1/userinfo",
		Config: oauth2.Config{ClientID: id, ClientSecret: secret, RedirectURL: callback, Endpoint: google.Endpoint, Scopes: []string{"openid", "email", "profile"}},
		Parse: func(m map[string]any) Profile {
			return Profile{Subject: str(m, "sub"), Email: str(m, "email"), Name: str(m, "name"), EmailVerified: boolean(m, "email_verified")}
		}}
}
