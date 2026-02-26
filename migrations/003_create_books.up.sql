CREATE TABLE books (
    book_id     UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    book_name   TEXT NOT NULL UNIQUE,
    book_type   TEXT NOT NULL CHECK (book_type IN ('trading', 'hedge', 'house')),
    owner_id    UUID NOT NULL REFERENCES users(user_id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_books_owner ON books(owner_id);
CREATE INDEX idx_books_type ON books(book_type);
