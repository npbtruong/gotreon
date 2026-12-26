// Package i18n translates the interface. The Vietnamese source string is the key,
// so untranslated text degrades to Vietnamese instead of an opaque identifier.
package i18n

import (
	"encoding/json"
	"io/fs"
	"path"
	"strings"
)

const Default = "vi"

// Locales offered in the interface, in display order.
var Locales = []struct{ Code, Name string }{{"vi", "Tiếng Việt"}, {"en", "English"}}

type Catalog struct{ messages map[string]map[string]string }

// Load reads <locale>.json files from a directory.
func Load(files fs.FS, dir string) (*Catalog, error) {
	c := &Catalog{messages: map[string]map[string]string{}}
	for _, l := range Locales {
		if l.Code == Default {
			continue
		}
		raw, err := fs.ReadFile(files, path.Join(dir, l.Code+".json"))
		if err != nil {
			return nil, err
		}
		m := map[string]string{}
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		c.messages[l.Code] = m
	}
	return c, nil
}

// T translates a source string.
func (c *Catalog) T(locale, s string) string {
	if c != nil {
		if v, ok := c.messages[locale][s]; ok && v != "" {
			return v
		}
	}
	return s
}

// Format translates and then fills {name} placeholders. A parameter called "@name"
// is itself an interface phrase: it is translated, may use the other parameters,
// and fills {name}. Plain parameters are user text and are never translated.
func (c *Catalog) Format(locale, s string, params map[string]string) string {
	plain := make([]string, 0, 2*len(params))
	for k, v := range params {
		if !strings.HasPrefix(k, "@") {
			plain = append(plain, "{"+k+"}", v)
		}
	}
	all := plain
	for k, v := range params {
		if name, ok := strings.CutPrefix(k, "@"); ok {
			all = append(all, "{"+name+"}", strings.NewReplacer(plain...).Replace(c.T(locale, v)))
		}
	}
	return strings.NewReplacer(all...).Replace(c.T(locale, s))
}

// Has reports whether a locale is supported.
func Has(code string) bool {
	for _, l := range Locales {
		if l.Code == code {
			return true
		}
	}
	return false
}
