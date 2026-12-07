-- An administrator can require two-step sign-in for a person. Until they have set it up, a correct
-- password earns only a set-up step (see identity.EnrollTwoFactor*), never a session. The flag stays when
-- two-step is reset, so a person who lost their phone sets it up again at the next sign-in.
ALTER TABLE users ADD COLUMN totp_required boolean NOT NULL DEFAULT false;
