-- A table created here is exempt from every rule.
CREATE TABLE widgets (
  id bigint PRIMARY KEY,
  owner_id bigint NOT NULL
);
CREATE INDEX idx_widgets_owner ON widgets (owner_id);
ALTER TABLE widgets ADD CONSTRAINT widgets_owner_fk FOREIGN KEY (owner_id) REFERENCES users (id);

-- Safe changes to existing tables.
ALTER TABLE users ADD COLUMN age integer NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN nickname text;
CREATE INDEX CONCURRENTLY idx_users_email ON users (email);
ALTER TABLE orders ADD CONSTRAINT orders_user_fk FOREIGN KEY (user_id) REFERENCES users (id) NOT VALID;
ALTER TABLE orders ADD CONSTRAINT orders_total_check CHECK (total >= 0) NOT VALID;
ALTER TABLE orders VALIDATE CONSTRAINT orders_user_fk;
