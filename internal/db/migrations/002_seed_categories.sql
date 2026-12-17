-- 002_seed_categories.sql
-- Seed default top-level categories for the library.

INSERT INTO categories (name, parent_id, slug) VALUES ('Book',           NULL, 'book');
INSERT INTO categories (name, parent_id, slug) VALUES ('Comic',          NULL, 'comic');
INSERT INTO categories (name, parent_id, slug) VALUES ('Graphic Novel',  NULL, 'graphic_novel');
INSERT INTO categories (name, parent_id, slug) VALUES ('Zine',           NULL, 'zine');
INSERT INTO categories (name, parent_id, slug) VALUES ('Manga',          NULL, 'manga');
INSERT INTO categories (name, parent_id, slug) VALUES ('Art Book',       NULL, 'art_book');
INSERT INTO categories (name, parent_id, slug) VALUES ('Magazine',       NULL, 'magazine');
INSERT INTO categories (name, parent_id, slug) VALUES ('Audiobook',      NULL, 'audiobook');
