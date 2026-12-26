package service_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/oauth"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/testkit"
)

var here = service.Client{IP: "203.0.113.5", UserAgent: "test"}

func user(k *testkit.Kit, id int64) *domain.User {
	k.T.Helper()
	u, err := k.Deps.Store.Users.Get(k.T.Context(), id, repository.With("StaffRole"))
	testkit.Must(k.T, err)
	return u
}

// link returns the token of the newest email to an address.
func link(k *testkit.Kit, to string) string {
	k.T.Helper()
	mail, err := k.Deps.Store.Emails.First(k.T.Context(), repository.Where("recipient = ?", to), repository.Order("id DESC"))
	testkit.Must(k.T, err)
	found := regexp.MustCompile(`token=([A-Za-z0-9_-]+)`).FindStringSubmatch(mail.HTML)
	if found == nil {
		k.T.Fatalf("the email %q has no link", mail.Subject)
	}
	return found[1]
}

func staff(k *testkit.Kit, name string, perms ...string) *domain.User {
	k.T.Helper()
	ctx := k.T.Context()
	r := &domain.StaffRole{Name: name, Permissions: perms}
	testkit.Must(k.T, k.Deps.Store.StaffRoles.Create(ctx, r))
	u := k.User(name, "")
	_, err := k.Deps.Store.Users.Update(ctx, map[string]any{"staff_role_id": r.ID}, repository.ByID(u.ID))
	testkit.Must(k.T, err)
	return user(k, u.ID)
}

// A form that was opened, or held open, before staff acted must not undo it.
func TestOldCopyOfAUserUndoesNothing(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	boss, target := staff(k, "Boss", domain.PermAll), staff(k, "Helper", domain.PermUsers)
	stale := *target
	testkit.Must(t, k.Admin.SetStaffRole(ctx, boss, target.ID, 0))
	testkit.Must(t, k.Admin.SuspendUser(ctx, boss, target.ID, "abuse"))
	testkit.Must(t, k.Users.UpdateProfile(ctx, &stale, service.ProfileInput{Name: "New", Username: "new-name", Country: "VN", Locale: "vi"}))
	testkit.Must(t, k.Users.UpdateNotifications(ctx, &stale, nil, nil))
	testkit.Must(t, k.Users.SetLocale(ctx, &stale, "en"))
	now := user(k, target.ID)
	eq(t, "name", now.DisplayName, "New")
	eq(t, "status", now.Status, domain.UserSuspended)
	eq(t, "still staff", now.IsStaff(), false)

	c, _ := k.Creator("Lan")
	old := *c
	testkit.Must(t, k.Admin.SetCreatorStatus(ctx, c.ID, domain.CreatorSuspended, "abuse"))
	testkit.Must(t, k.Creators.UpdatePage(ctx, &old, service.PageInput{Name: "Lan 2", Slug: old.Slug, Layout: "grid"}))
	testkit.Must(t, k.Creators.UpdateCommunity(ctx, &old, service.CommunityInput{CommentPolicy: domain.AccessPublic, MessagePolicy: domain.AccessPublic}))
	c = k.Reload(c)
	eq(t, "page name", c.Name, "Lan 2")
	eq(t, "page status", c.Status, domain.CreatorSuspended)
}

func TestRecoveryCodeWorksOnce(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	u := k.User("Fan", "")
	secret := k.Deps.Keys.Encrypt("JBSWY3DPEHPK3PXP")
	u.TOTPSecret, u.TOTPEnabled, u.RecoveryCodes = secret, true, []string{security.Hash("AAAAA-BBBBB"), security.Hash("CCCCC-DDDDD")}
	testkit.Must(t, k.Deps.Store.Users.Save(ctx, u))
	first, second := *u, *u // two browsers that wait for the code
	testkit.Must(t, k.Auth.CheckTOTP(ctx, &first, "aaaaa-bbbbb"))
	if k.Auth.CheckTOTP(ctx, &second, "AAAAA-BBBBB") == nil {
		t.Error("a recovery code worked twice")
	}
	eq(t, "codes left", len(user(k, u.ID).RecoveryCodes), 1)
}

// Somebody registers the address of a victim and waits for the victim to use it.
func TestMailboxOwnerTakesOverAnUnverifiedAccount(t *testing.T) {
	for _, way := range []string{domain.TokenMagicLink, domain.TokenResetPassword} {
		k := testkit.New(t)
		ctx := t.Context()
		const mail, bad = "victim@example.com", "attacker password"
		u, err := k.Auth.Register(ctx, service.RegisterInput{Name: "Attacker", Email: mail, Password: bad})
		testkit.Must(t, err)
		verify := link(k, mail)
		cookie, err := k.Auth.StartSession(ctx, u, here, nil)
		testkit.Must(t, err)
		token, err := k.Developer.CreateToken(ctx, u.ID, "back door", []string{"identity"})
		testkit.Must(t, err)
		_, err = k.Auth.SocialLogin(ctx, "google", oauth.Profile{Subject: "attacker", Email: "attacker@example.com", EmailVerified: true}, u, "vi", "")
		testkit.Must(t, err)

		if k.Auth.VerifyEmail(ctx, k.User("Victim Elsewhere", ""), verify) == nil {
			t.Error("a click by somebody else verified the account")
		}
		testkit.Must(t, k.Auth.SendLoginEmail(ctx, mail, way, here))
		if way == domain.TokenMagicLink {
			_, err = k.Auth.MagicLogin(ctx, link(k, mail))
		} else {
			err = k.Auth.ResetPassword(ctx, link(k, mail), "victim password")
		}
		testkit.Must(t, err)

		eq(t, way+": verified", user(k, u.ID).IsVerified(), true)
		if _, _, err := k.Auth.Login(ctx, mail, bad, here); err == nil {
			t.Errorf("%s: the old password still works", way)
		}
		if _, _, err := k.Auth.Resolve(ctx, cookie); err == nil {
			t.Errorf("%s: the old session still works", way)
		}
		if _, err := k.Developer.Authenticate(ctx, token); err == nil {
			t.Errorf("%s: the old API token still works", way)
		}
		if n, _ := k.Deps.Store.Identities.Count(ctx, repository.Where("user_id = ?", u.ID)); n != 0 {
			t.Errorf("%s: the attacker's Google login is still linked", way)
		}
	}
}

func TestResetAndEmailChangeCloseOldDoors(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	u := k.User("Fan", "")
	old := u.Email
	token, err := k.Developer.CreateToken(ctx, u.ID, "script", []string{"identity"})
	testkit.Must(t, err)
	for subject, mail := range map[string]string{"mine": old, "stranger": "stranger@example.com"} {
		_, err := k.Auth.SocialLogin(ctx, "google", oauth.Profile{Subject: subject, Email: mail, EmailVerified: true}, u, "vi", "")
		testkit.Must(t, err)
	}
	if n, _ := k.Deps.Store.Notifications.Count(ctx, repository.Where("user_id = ? AND kind = ?", u.ID, "security")); n != 2 {
		t.Errorf("security notices about linked logins = %d, want 2", n)
	}
	testkit.Must(t, k.Auth.SendLoginEmail(ctx, old, domain.TokenMagicLink, here))
	magic := link(k, old)
	testkit.Must(t, k.Auth.SendLoginEmail(ctx, old, domain.TokenResetPassword, here))
	testkit.Must(t, k.Auth.ResetPassword(ctx, link(k, old), "a new password"))
	if _, err := k.Auth.MagicLogin(ctx, magic); err == nil {
		t.Error("an older login link works after the reset")
	}
	if _, err := k.Developer.Authenticate(ctx, token); err == nil {
		t.Error("an API token works after the reset")
	}
	ids, err := k.Deps.Store.Identities.List(ctx, repository.Where("user_id = ?", u.ID))
	testkit.Must(t, err)
	if len(ids) != 1 || ids[0].Subject != "mine" {
		t.Errorf("logins after the reset = %+v", ids)
	}

	testkit.Must(t, k.Auth.SendLoginEmail(ctx, old, domain.TokenMagicLink, here))
	magic = link(k, old)
	u = user(k, u.ID)
	testkit.Must(t, k.Auth.RequestEmailChange(ctx, u, "a new password", "new@example.com"))
	testkit.Must(t, k.Auth.ConfirmEmailChange(ctx, link(k, "new@example.com")))
	if _, err := k.Auth.MagicLogin(ctx, magic); err == nil {
		t.Error("a link sent to the old address still works")
	}
	if ok, _ := k.Deps.Store.Emails.Exists(ctx, repository.Where("recipient = ? AND kind = ?", old, "email_changed")); !ok {
		t.Error("the old address was not told about the change")
	}
}

func TestStrangersCannotLockAnAccount(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	u := k.User("Fan", "")
	_, err := k.Deps.Store.Users.Update(ctx, map[string]any{"password_hash": security.HashPassword("right password")}, repository.ByID(u.ID))
	testkit.Must(t, err)
	for range 12 {
		_, _, err = k.Auth.Login(ctx, u.Email, "wrong", service.Client{IP: "198.51.100.1"})
	}
	if !errors.Is(err, domain.ErrRateLimited) {
		t.Errorf("guessing from one place = %v, want a limit", err)
	}
	if _, _, err := k.Auth.Login(ctx, u.Email, "right password", here); err != nil {
		t.Errorf("the owner is locked out: %v", err)
	}
	if _, err := service.NormalizeEmail(strings.Repeat("a", 250) + "@example.com"); err == nil {
		t.Error("an endless address was accepted")
	}
}

func TestStaffCannotReachAboveThemselves(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	boss := staff(k, "Boss", domain.PermAll)
	manager := staff(k, "Manager", domain.PermUsers, domain.PermStaff, domain.PermCreators)
	support := staff(k, "Support", domain.PermUsers)
	for name, act := range map[string]func(*domain.User, int64) error{
		"suspend":      func(s *domain.User, id int64) error { return k.Admin.SuspendUser(ctx, s, id, "x") },
		"restore":      func(s *domain.User, id int64) error { return k.Admin.RestoreUser(ctx, s, id) },
		"reset 2FA":    func(s *domain.User, id int64) error { return k.Admin.ResetTOTP(ctx, s, id) },
		"sign out":     func(s *domain.User, id int64) error { return k.Admin.SignOut(ctx, s, id) },
		"verify email": func(s *domain.User, id int64) error { return k.Admin.VerifyEmail(ctx, s, id) },
	} {
		if act(manager, boss.ID) == nil || act(support, manager.ID) == nil || act(boss, boss.ID) == nil {
			t.Errorf("%s works on a colleague with more rights, or on oneself", name)
		}
		testkit.Must(t, act(manager, support.ID))
		testkit.Must(t, k.Admin.RestoreUser(ctx, boss, support.ID))
	}
	c, _ := k.Creator("Lan")
	if err := k.Admin.SetCreatorFlag(ctx, manager, c.ID, "is_verified"); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("identity check skipped: %v", err)
	}
	testkit.Must(t, k.Admin.SetCreatorFlag(ctx, manager, c.ID, "is_featured"))

	unproven := k.User("Unproven", "")
	_, err := k.Deps.Store.Users.Update(ctx, map[string]any{"email_verified_at": nil}, repository.ByID(unproven.ID))
	testkit.Must(t, err)
	if k.Admin.SetStaffRole(ctx, boss, unproven.ID, *support.StaffRoleID) == nil {
		t.Error("an unverified address became staff")
	}

	// The command line tool also cleans an account that somebody else may have made.
	cookie, err := k.Auth.StartSession(ctx, unproven, here, nil)
	testkit.Must(t, err)
	owner, err := k.Admin.EnsureOwner(ctx, unproven.Email, "owner password")
	testkit.Must(t, err)
	eq(t, "owner can do everything", user(k, owner.ID).Can(domain.PermStaff), true)
	if _, _, err := k.Auth.Resolve(ctx, cookie); err == nil {
		t.Error("an old session became an owner session")
	}
}

func TestVisitEndsWithTheStaffRole(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	boss, support, fan := staff(k, "Boss", domain.PermAll), staff(k, "Support", domain.PermUsers), k.User("Fan", "")
	raw, err := k.Admin.Impersonate(ctx, support, fan.ID, here)
	testkit.Must(t, err)
	_, _, err = k.Auth.Resolve(ctx, raw)
	testkit.Must(t, err)
	testkit.Must(t, k.Admin.SetStaffRole(ctx, boss, support.ID, 0))
	if _, _, err := k.Auth.Resolve(ctx, raw); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("the visit goes on after the role was removed: %v", err)
	}
}

// --- Content ------------------------------------------------------------------------------

func upload(k *testkit.Kit, name string, data []byte) *multipart.FileHeader {
	k.T.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	part, err := w.CreateFormFile("file", name)
	testkit.Must(k.T, err)
	_, _ = part.Write(data)
	_ = w.Close()
	r := httptest.NewRequest(http.MethodPost, "/", &b)
	r.Header.Set("Content-Type", w.FormDataContentType())
	testkit.Must(k.T, r.ParseMultipartForm(1<<20))
	return r.MultipartForm.File["file"][0]
}

// png returns the start of a picture that claims to have the given size.
func png(w, h uint32) []byte {
	head := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32([]byte("IHDR"), w), h)
	head = append(head, 8, 6, 0, 0, 0)
	out := binary.BigEndian.AppendUint32([]byte("\x89PNG\r\n\x1a\n"), 13)
	return binary.BigEndian.AppendUint32(append(out, head...), crc32.ChecksumIEEE(head))
}

func TestHugePicturesAndFullStorageAreRefused(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, _ := k.Creator("Lan")
	in := func(w, h uint32) service.UploadInput {
		return service.UploadInput{UserID: c.UserID, CreatorID: &c.ID, Header: upload(k, "a.png", png(w, h)), ImageOnly: true}
	}
	for _, size := range [][2]uint32{{60_000, 100}, {100, 60_000}, {7000, 7000}, {1 << 31, 1 << 31}} {
		if _, err := k.Media.Upload(ctx, in(size[0], size[1])); err == nil {
			t.Errorf("a picture of %d × %d was accepted", size[0], size[1])
		}
	}
	m, err := k.Media.Upload(ctx, in(4000, 3000))
	testkit.Must(t, err)
	_, err = k.Deps.Store.Media.Update(ctx, map[string]any{"size": int64(50) << 30}, repository.Where("id = ?", m.ID))
	testkit.Must(t, err)
	if _, err := k.Media.Upload(ctx, in(40, 30)); err == nil {
		t.Error("a page can fill the disk")
	}
}

func TestQuipCannotPublishFilesOfOthers(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	victim, _ := k.Creator("Victim")
	thief, _ := k.Creator("Thief")
	m, err := k.Media.Upload(ctx, service.UploadInput{UserID: victim.UserID, CreatorID: &victim.ID, Header: upload(k, "secret.png", png(10, 10)), ImageOnly: true})
	testkit.Must(t, err)
	if _, err := k.Posts.Quip(ctx, thief, user(k, thief.UserID), service.QuipInput{Body: "look", MediaID: m.ID}); err == nil {
		t.Error("a quip shows the private file of another page")
	}
	m, err = k.Media.Get(ctx, m.ID)
	testkit.Must(t, err)
	eq(t, "file became public", m.IsPublic, false)
	_, err = k.Posts.Quip(ctx, victim, user(k, victim.UserID), service.QuipInput{Body: "mine", MediaID: m.ID})
	testkit.Must(t, err)
}

func TestCommentsFollowThePost(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan", 1000)
	owner, fan := user(k, c.UserID), k.User("Fan", okCard)
	join(k, fan, c, tiers[0], domain.Monthly)
	p, err := k.Posts.Save(ctx, c, owner, service.PostInput{Kind: "text", Title: "Locked", Body: "<p>x</p>", Access: domain.AccessPaid, Comments: true, Action: "publish"})
	testkit.Must(t, err)
	cm, err := k.Comments.Create(ctx, fan, p.ID, 0, "the secret is 42")
	testkit.Must(t, err)
	seen := func(u *domain.User) int {
		t.Helper()
		v, err := k.Posts.View(ctx, u, p.ID)
		testkit.Must(t, err)
		list, err := k.Comments.List(ctx, u, v, "", 1)
		testkit.Must(t, err)
		return len(list.Items)
	}
	eq(t, "comments for a member", seen(fan), 1)
	eq(t, "comments for a guest", seen(nil), 0)
	eq(t, "comments for a stranger", seen(k.User("Stranger", "")), 0)

	_, err = k.Comments.Moderate(ctx, fan, cm.ID, "delete")
	testkit.Must(t, err)
	if _, err := k.Comments.Moderate(ctx, owner, cm.ID, "approve"); err == nil {
		t.Error("a removed comment came back")
	}

	// A page that is closed again shows its posts only to members.
	_, err = k.Deps.Store.Creators.Update(ctx, map[string]any{"status": domain.CreatorDraft}, repository.ByID(c.ID))
	testkit.Must(t, err)
	if _, err := k.Posts.View(ctx, nil, p.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a guest reads a post of a closed page: %v", err)
	}
	_, err = k.Posts.View(ctx, fan, p.ID)
	testkit.Must(t, err)
}

func TestUnsentMessageLeavesTheList(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, _ := k.Creator("Lan")
	fan := k.User("Fan", "")
	_, err := k.Deps.Store.Creators.Update(ctx, map[string]any{"message_policy": domain.AccessPublic}, repository.ByID(c.ID))
	testkit.Must(t, err)
	conv, err := k.Messages.Start(ctx, c.ID, fan.ID)
	testkit.Must(t, err)
	m, err := k.Messages.Send(ctx, conv, fan, service.MessageInput{Body: "my phone number"})
	testkit.Must(t, err)
	testkit.Must(t, k.Messages.Unsend(ctx, fan.ID, m.ID))
	conv, err = k.Deps.Store.Conversations.Get(ctx, conv.ID)
	testkit.Must(t, err)
	if strings.Contains(conv.LastMessage, "phone") {
		t.Errorf("the list still shows %q", conv.LastMessage)
	}
}

func TestEmailTemplatesCoverEveryKey(t *testing.T) {
	for _, key := range []string{"verify_email", "reset_password", "magic_link", "change_email", "email_changed"} {
		if !slices.ContainsFunc(service.DefaultEmailTemplates, func(e domain.EmailTemplate) bool { return e.Key == key }) {
			t.Errorf("no email template %q", key)
		}
	}
}
