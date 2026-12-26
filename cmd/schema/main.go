// Command schema prints the DDL that matches the domain models. Use it as the
// starting point when writing a new migration:
//
//	go run ./cmd/schema > /tmp/schema.sql
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"github.com/npbtruong/gotreon/internal/domain"
)

func main() {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err == nil {
		err = db.AutoMigrate(domain.AllModels()...)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var ddl []string
	db.Raw("SELECT sql FROM sqlite_master WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite_%' ORDER BY type = 'index', rowid").Scan(&ddl)
	for _, s := range ddl {
		s = strings.ReplaceAll(s, "`", "")
		if strings.HasPrefix(s, "CREATE TABLE") {
			i := strings.Index(s, "(")
			s = s[:i+1] + "\n    " + strings.Join(splitColumns(s[i+1:len(s)-1]), ",\n    ") + "\n)"
		}
		fmt.Print(s, ";\n\n")
	}
}

// splitColumns splits on commas outside parentheses.
func splitColumns(s string) (out []string) {
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(s[start:]))
}
