-- Whether an organization is public, private or semi-private. Says who owns and answers for it; it grants nothing by itself.
ALTER TABLE organizations ADD COLUMN level text NOT NULL DEFAULT 'private'
  CHECK (level IN ('public', 'private', 'semi_private'));
