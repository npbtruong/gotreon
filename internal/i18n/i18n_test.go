package i18n

import (
	"testing"
	"testing/fstest"
)

func TestFormat(t *testing.T) {
	files := fstest.MapFS{"l/en.json": {Data: []byte(`{"Khoản rút {amount} {title}":"Your payout of {amount} {title}","không thành công: {note}":"failed: {note}"}`)}}
	c, err := Load(files, "l")
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]string{"amount": "$5", "@title": "không thành công: {note}", "note": "{amount}"}
	if got, want := c.Format("en", "Khoản rút {amount} {title}", params), "Your payout of $5 failed: {amount}"; got != want {
		t.Errorf("got %q, want %q: user text must not be expanded", got, want)
	}
	if got, want := c.Format("vi", "Khoản rút {amount} {title}", params), "Khoản rút $5 không thành công: {amount}"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
