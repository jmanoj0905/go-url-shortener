-- INCREMENT BY has to match blockSize in internal/link/allocator.go.
-- Each nextval() hands one process a private block of 1000 ids.
CREATE SEQUENCE link_id_seq INCREMENT BY 1000 START WITH 1;

CREATE TABLE links (
  id         BIGINT PRIMARY KEY,
  url        TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
