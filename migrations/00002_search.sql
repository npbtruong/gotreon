-- +goose Up
-- Full-text search. remove_diacritics lets "nguyen" find "Nguyễn"; the letter đ has
-- no decomposition, so it is folded to d explicitly.
CREATE VIRTUAL TABLE search_index USING fts5(kind UNINDEXED, ref UNINDEXED, title, body, tokenize = "unicode61 remove_diacritics 2");

-- +goose StatementBegin
CREATE TRIGGER creators_search_ai AFTER INSERT ON creators BEGIN
    INSERT INTO search_index(kind, ref, title, body) VALUES ('creator', NEW.id, replace(replace(NEW.name || ' ' || NEW.slug, 'đ', 'd'), 'Đ', 'D'), replace(replace(coalesce(NEW.tagline, '') || ' ' || coalesce(NEW.tags, ''), 'đ', 'd'), 'Đ', 'D'));
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER creators_search_au AFTER UPDATE OF name, slug, tagline, tags ON creators BEGIN
    DELETE FROM search_index WHERE kind = 'creator' AND ref = OLD.id;
    INSERT INTO search_index(kind, ref, title, body) VALUES ('creator', NEW.id, replace(replace(NEW.name || ' ' || NEW.slug, 'đ', 'd'), 'Đ', 'D'), replace(replace(coalesce(NEW.tagline, '') || ' ' || coalesce(NEW.tags, ''), 'đ', 'd'), 'Đ', 'D'));
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER creators_search_ad AFTER DELETE ON creators BEGIN
    DELETE FROM search_index WHERE kind = 'creator' AND ref = OLD.id;
END;
-- +goose StatementEnd
-- Only the title and the public teaser are indexed: indexing the body would leak paid content.
-- +goose StatementBegin
CREATE TRIGGER posts_search_ai AFTER INSERT ON posts BEGIN
    INSERT INTO search_index(kind, ref, title, body) VALUES ('post', NEW.id, replace(replace(coalesce(NEW.title, ''), 'đ', 'd'), 'Đ', 'D'), replace(replace(coalesce(NEW.teaser, ''), 'đ', 'd'), 'Đ', 'D'));
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER posts_search_au AFTER UPDATE OF title, teaser ON posts BEGIN
    DELETE FROM search_index WHERE kind = 'post' AND ref = OLD.id;
    INSERT INTO search_index(kind, ref, title, body) VALUES ('post', NEW.id, replace(replace(coalesce(NEW.title, ''), 'đ', 'd'), 'Đ', 'D'), replace(replace(coalesce(NEW.teaser, ''), 'đ', 'd'), 'Đ', 'D'));
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER posts_search_ad AFTER DELETE ON posts BEGIN
    DELETE FROM search_index WHERE kind = 'post' AND ref = OLD.id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER posts_search_ad;
DROP TRIGGER posts_search_au;
DROP TRIGGER posts_search_ai;
DROP TRIGGER creators_search_ad;
DROP TRIGGER creators_search_au;
DROP TRIGGER creators_search_ai;
DROP TABLE search_index;
