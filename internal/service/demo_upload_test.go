package service_test

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	pictures "image/png"
	"io"
	"testing"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/testkit"
)

// Strangers may not use a public demo to spread files under our address.
func TestDemoTakesOnlyPicturesItDrewAgain(t *testing.T) {
	k := testkit.New(t, func(d *service.Deps) { d.Config.Demo = true })
	ctx, u := t.Context(), k.User("Fan", "")
	send := func(user int64, name string, data []byte) (*domain.Media, error) {
		return k.Media.Upload(ctx, service.UploadInput{UserID: user, Header: upload(k, name, data)})
	}
	for name, data := range map[string]string{
		"setup.exe": "MZ\x90\x00\x03\x00\x00\x00", "page.html": "<!doctype html><script>alert(1)</script>", "photo.jpg": "#!/bin/sh\nrm -rf /",
		"logo.svg": `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`, "book.pdf": "%PDF-1.7\n", "pack.zip": "PK\x03\x04\x14\x00", "film.mp4": "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom",
	} {
		if m, err := send(u.ID, name, []byte(data)); err == nil {
			t.Errorf("the demo keeps %s as %s", name, m.Mime)
		}
	}
	img := image.NewPaletted(image.Rect(0, 0, 40, 30), color.Palette{color.Transparent, color.Black})
	img.SetColorIndex(3, 3, 1)
	hidden := []byte("MZ<script>alert(1)</script><?php system($_GET[0]);")
	encode := map[string]func(io.Writer) error{
		"a.png": func(w io.Writer) error { return pictures.Encode(w, img) },
		"a.gif": func(w io.Writer) error { return gif.Encode(w, img, nil) },
	}
	for name, write := range encode {
		var b bytes.Buffer
		testkit.Must(t, write(&b))
		m, err := send(u.ID, name, append(b.Bytes(), hidden...))
		testkit.Must(t, err)
		f, mime, err := k.Media.Open(m, false)
		testkit.Must(t, err)
		kept, _ := io.ReadAll(f)
		_ = f.Close()
		if bytes.Contains(kept, []byte("script")) || mime != "image/png" {
			t.Errorf("%s was kept as it came (%s)", name, mime)
		}
		if again, err := pictures.Decode(bytes.NewReader(kept)); err != nil || again.Bounds().Dx() != 40 {
			t.Errorf("%s is no picture any more: %v", name, err)
		} else if _, _, _, a := again.At(0, 0).RGBA(); a != 0 {
			t.Errorf("%s lost its transparency", name)
		}
	}
	var b bytes.Buffer
	testkit.Must(t, pictures.Encode(&b, img))
	h := upload(k, "a.png", b.Bytes())
	h.Size = 101 << 20
	if _, err := k.Media.Upload(ctx, service.UploadInput{UserID: u.ID, Header: h}); err == nil {
		t.Error("the demo takes more than it has room for")
	}
	stranger := domain.NewUser("stranger@example.com", "stranger", "Stranger")
	testkit.Must(t, k.Deps.Store.Users.Create(ctx, stranger))
	if _, err := send(stranger.ID, "a.png", b.Bytes()); err == nil {
		t.Error("somebody whom nobody confirmed can upload")
	}
}

func TestAddressesOfOneCustomerCountTogether(t *testing.T) {
	for ip, want := range map[string]string{"203.0.113.7": "203.0.113.7", "::ffff:203.0.113.7": "203.0.113.7", "2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64", "2001:db8:1:2:ffff::1": "2001:db8:1:2::/64", "fe80::1%eth0": "fe80::/64", "": ""} {
		if got := (service.Client{IP: ip}).Network(); got != want {
			t.Errorf("%q counts as %q, want %q", ip, got, want)
		}
	}
}
