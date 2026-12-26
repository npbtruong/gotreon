// Package repository is the only place that talks to the database.
//
// Simple access goes through the generic Repo[T] with composable scopes.
// Anything that joins or aggregates is a named method on Store (see the
// *_queries.go files), so SQL never spreads into the services.
package repository

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/npbtruong/gotreon/internal/domain"
)

type Scope = func(*gorm.DB) *gorm.DB

func Where(query string, args ...any) Scope {
	return func(db *gorm.DB) *gorm.DB { return db.Where(query, args...) }
}
func Order(by string) Scope { return func(db *gorm.DB) *gorm.DB { return db.Order(by) } }
func Limit(n int) Scope     { return func(db *gorm.DB) *gorm.DB { return db.Limit(n) } }
func Offset(n int) Scope    { return func(db *gorm.DB) *gorm.DB { return db.Offset(n) } }
func With(assoc ...string) Scope {
	return func(db *gorm.DB) *gorm.DB {
		for _, a := range assoc {
			db = db.Preload(a)
		}
		return db
	}
}

// WithOrdered preloads an association in a given order.
func WithOrdered(assoc, by string) Scope {
	return func(db *gorm.DB) *gorm.DB {
		return db.Preload(assoc, func(tx *gorm.DB) *gorm.DB { return tx.Order(by) })
	}
}

// If applies the scope only when the condition holds; handy for filters.
func If(cond bool, s Scope) Scope {
	if cond {
		return s
	}
	return func(db *gorm.DB) *gorm.DB { return db }
}

// Like matches a substring in any of the columns, treating % and _ literally.
func Like(term string, columns ...string) Scope {
	pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(term) + "%"
	parts := make([]string, len(columns))
	args := make([]any, len(columns))
	for i, c := range columns {
		parts[i], args[i] = c+` LIKE ? ESCAPE '\'`, pattern
	}
	return Where("("+strings.Join(parts, " OR ")+")", args...)
}

type txKey struct{}

// conn returns the transaction stored in the context, or the pool.
func conn(ctx context.Context, db *gorm.DB) *gorm.DB {
	if tx, ok := ctx.Value(txKey{}).(*gorm.DB); ok {
		return tx.WithContext(ctx)
	}
	return db.WithContext(ctx)
}

// Tx runs fn in a transaction carried by the context. Nested calls join the
// outer transaction, so services can be combined freely.
func (s *Store) Tx(ctx context.Context, fn func(ctx context.Context) error) error {
	if _, ok := ctx.Value(txKey{}).(*gorm.DB); ok {
		return fn(ctx)
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(context.WithValue(ctx, txKey{}, tx))
	})
}

func (s *Store) q(ctx context.Context) *gorm.DB { return conn(ctx, s.db) }

// Repo offers type-safe access to one table.
type Repo[T any] struct{ db *gorm.DB }

func (r Repo[T]) q(ctx context.Context, scopes []Scope) *gorm.DB {
	return conn(ctx, r.db).Model(new(T)).Scopes(scopes...)
}

func mapErr(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return domain.ErrNotFound
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return domain.ErrConflict
	}
	return err
}

// First returns the first match or ErrNotFound.
func (r Repo[T]) First(ctx context.Context, scopes ...Scope) (*T, error) {
	var v T
	if err := r.q(ctx, scopes).Take(&v).Error; err != nil {
		return nil, mapErr(err)
	}
	return &v, nil
}

// Get loads a row by primary key.
func (r Repo[T]) Get(ctx context.Context, id any, scopes ...Scope) (*T, error) {
	return r.First(ctx, append(scopes, func(db *gorm.DB) *gorm.DB {
		return db.Where(clause.Eq{Column: clause.PrimaryColumn, Value: id})
	})...)
}

// Maybe is First without an error for missing rows: it returns nil, nil.
func (r Repo[T]) Maybe(ctx context.Context, scopes ...Scope) (*T, error) {
	v, err := r.First(ctx, scopes...)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	return v, err
}

func (r Repo[T]) List(ctx context.Context, scopes ...Scope) ([]T, error) {
	out := []T{}
	return out, r.q(ctx, scopes).Find(&out).Error
}

func (r Repo[T]) Count(ctx context.Context, scopes ...Scope) (int64, error) {
	var n int64
	return n, r.q(ctx, scopes).Count(&n).Error
}

func (r Repo[T]) Exists(ctx context.Context, scopes ...Scope) (bool, error) {
	n, err := r.Count(ctx, append(scopes, Limit(1))...)
	return n > 0, err
}

// Page lists one page. filters are also used for the total; view only shapes
// the result (ordering, preloads).
func (r Repo[T]) Page(ctx context.Context, page, perPage int, filters []Scope, view ...Scope) (domain.Page[T], error) {
	p := domain.Page[T]{Number: max(1, page), PerPage: perPage}
	var err error
	if p.Total, err = r.Count(ctx, filters...); err != nil {
		return p, err
	}
	p.Items, err = r.List(ctx, append(append(append([]Scope{}, filters...), view...), Limit(perPage), Offset((p.Number-1)*perPage))...)
	return p, err
}

// Create inserts rows without touching their associations.
func (r Repo[T]) Create(ctx context.Context, v *T) error {
	return mapErr(conn(ctx, r.db).Omit(clause.Associations).Create(v).Error)
}

func (r Repo[T]) CreateAll(ctx context.Context, v []T) error {
	if len(v) == 0 {
		return nil
	}
	return mapErr(conn(ctx, r.db).Omit(clause.Associations).CreateInBatches(v, 200).Error)
}

// CreateIgnore inserts and reports false when a unique key already exists.
func (r Repo[T]) CreateIgnore(ctx context.Context, v *T) (bool, error) {
	res := conn(ctx, r.db).Omit(clause.Associations).Clauses(clause.OnConflict{DoNothing: true}).Create(v)
	return res.RowsAffected > 0, res.Error
}

// Upsert inserts or replaces every column on primary key conflict.
func (r Repo[T]) Upsert(ctx context.Context, v *T) error {
	return conn(ctx, r.db).Omit(clause.Associations).Clauses(clause.OnConflict{UpdateAll: true}).Create(v).Error
}

// Save writes every column of an existing row, without its associations.
func (r Repo[T]) Save(ctx context.Context, v *T) error {
	return mapErr(conn(ctx, r.db).Omit(clause.Associations).Save(v).Error)
}

// Update changes some columns of the matching rows and returns how many matched.
func (r Repo[T]) Update(ctx context.Context, values map[string]any, scopes ...Scope) (int64, error) {
	res := r.q(ctx, scopes).Updates(values)
	return res.RowsAffected, mapErr(res.Error)
}

// Patch writes only the named columns of v. Use it instead of Save when v was read
// earlier: a stale copy must not bring back a role, a password or a status.
func (r Repo[T]) Patch(ctx context.Context, v *T, columns ...string) error {
	res := conn(ctx, r.db).Model(v).Select(columns).Updates(v)
	if res.Error == nil && res.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return mapErr(res.Error)
}

// Delete removes the matching rows. A scope is mandatory.
func (r Repo[T]) Delete(ctx context.Context, first Scope, rest ...Scope) (int64, error) {
	res := conn(ctx, r.db).Scopes(append(rest, first)...).Delete(new(T))
	return res.RowsAffected, res.Error
}

// ByID is the most common scope.
func ByID(id any) Scope { return Where("id = ?", id) }

// Raw SQL expression for counters, e.g. Expr("likes + ?", 1).
func Expr(sql string, args ...any) any { return gorm.Expr(sql, args...) }

// ReplaceLinks rewrites a many-to-many association.
func ReplaceLinks[T any](ctx context.Context, s *Store, owner any, assoc string, items []T) error {
	return s.q(ctx).Model(owner).Omit(assoc + ".*").Association(assoc).Replace(items)
}
