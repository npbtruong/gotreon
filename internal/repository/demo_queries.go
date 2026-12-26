package repository

import (
	"context"
	"strings"
)

// ShiftDates moves every stored date forward by whole days, so that ready-made demo
// data looks recent. Dates without a value (year 1) stay as they are.
func (s *Store) ShiftDates(ctx context.Context, days int) error {
	return s.Tx(ctx, func(ctx context.Context) error {
		db := conn(ctx, s.db)
		var columns []struct{ Owner, Name string }
		err := db.Raw(`SELECT m.name AS owner, c.name AS name FROM sqlite_master m JOIN pragma_table_info(m.name) c
			WHERE m.type = 'table' AND lower(c.type) = 'datetime' ORDER BY m.name`).Scan(&columns).Error
		if err != nil {
			return err
		}
		sets, args := map[string][]string{}, map[string][]any{}
		for _, c := range columns {
			name := `"` + c.Name + `"`
			sets[c.Owner] = append(sets[c.Owner], name+` = CASE WHEN `+name+` >= '1900' THEN date(substr(`+name+`, 1, 10), ? || ' days') || substr(`+name+`, 11) ELSE `+name+` END`)
			args[c.Owner] = append(args[c.Owner], days)
		}
		for table, set := range sets {
			if err := db.Exec(`UPDATE "`+table+`" SET `+strings.Join(set, ", "), args[table]...).Error; err != nil {
				return err
			}
		}
		// Two steps, because one visitor has a row per day and the days are unique.
		if err := db.Exec(`UPDATE page_views SET day = '~' || date(day, ? || ' days')`, days).Error; err != nil {
			return err
		}
		return db.Exec(`UPDATE page_views SET day = substr(day, 2)`).Error
	})
}
