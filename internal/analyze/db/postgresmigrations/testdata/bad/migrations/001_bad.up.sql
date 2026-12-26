-- Unsafe changes to existing tables.
ALTER TABLE users ADD COLUMN age integer NOT NULL;

CREATE INDEX idx_users_email ON users (email);

ALTER TABLE users ALTER COLUMN name TYPE text;

ALTER TABLE users DROP COLUMN legacy;

DROP TABLE old_users;

ALTER TABLE orders
  ADD CONSTRAINT orders_user_fk FOREIGN KEY (user_id) REFERENCES users (id);

ALTER TABLE orders ADD CONSTRAINT orders_total_check CHECK (total >= 0);

ALTER TABLE users RENAME COLUMN name TO full_name;

ALTER TABLE users RENAME TO accounts;
