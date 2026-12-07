-- M2: farmers, farmer groups, farms/plots, consent records and merges.

-- Trigram similarity for fuzzy duplicate detection and name search.
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE farmer_groups (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations (id),
  code            text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9-]{0,31}$'),
  name            text NOT NULL CHECK (length(trim(name)) > 0),
  facility_id     uuid,
  status          text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, code),
  UNIQUE (id, organization_id),
  FOREIGN KEY (facility_id, organization_id) REFERENCES facilities (id, organization_id)
);

-- Per-organization sequence for human-readable farmer numbers (F000001, ...).
CREATE TABLE farmer_number_counters (
  organization_id uuid PRIMARY KEY REFERENCES organizations (id),
  last_value      bigint NOT NULL
);

CREATE TABLE farmers (
  id                    uuid PRIMARY KEY, -- may be generated offline by the mobile app
  organization_id       uuid NOT NULL REFERENCES organizations (id),
  farmer_number         text NOT NULL,
  full_name             text NOT NULL CHECK (length(trim(full_name)) > 0),
  -- Lower-case name tokens, sorted, so "Uwimana Marie" and "Marie Uwimana" match.
  name_search           text NOT NULL,
  gender                text NOT NULL DEFAULT 'unspecified' CHECK (gender IN ('female', 'male', 'other', 'unspecified')),
  year_of_birth         int CHECK (year_of_birth BETWEEN 1900 AND 2100),
  phone                 text CHECK (phone ~ '^\+[1-9][0-9]{7,14}$'),
  -- National ID: AES-GCM ciphertext, keyed HMAC for exact matching, last 4 for display.
  national_id_encrypted text,
  national_id_index     text,
  national_id_last4     text,
  home_facility_id      uuid NOT NULL,
  group_id              uuid,
  province              text,
  district              text,
  sector                text,
  cell                  text,
  village               text,
  membership_status     text NOT NULL DEFAULT 'member' CHECK (membership_status IN ('member', 'non_member', 'applicant')),
  membership_date       date,
  payout_method         text NOT NULL DEFAULT 'cash' CHECK (payout_method IN ('cash', 'mtn_momo', 'airtel_money', 'bank')),
  payout_account        text,
  status                text NOT NULL DEFAULT 'active'
                          CHECK (status IN ('pending_verification', 'active', 'suspended', 'exited', 'merged')),
  merged_into_id        uuid,
  registered_by         uuid REFERENCES users (id),
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organization_id, farmer_number),
  UNIQUE (id, organization_id),
  FOREIGN KEY (home_facility_id, organization_id) REFERENCES facilities (id, organization_id),
  FOREIGN KEY (group_id, organization_id) REFERENCES farmer_groups (id, organization_id),
  FOREIGN KEY (merged_into_id, organization_id) REFERENCES farmers (id, organization_id),
  CHECK ((status = 'merged') = (merged_into_id IS NOT NULL)),
  CHECK ((national_id_encrypted IS NULL) = (national_id_index IS NULL))
);
-- One active farmer per national ID within a cooperative.
CREATE UNIQUE INDEX farmers_national_id_uniq ON farmers (organization_id, national_id_index)
  WHERE national_id_index IS NOT NULL AND status <> 'merged';
CREATE INDEX farmers_org_facility_idx ON farmers (organization_id, home_facility_id);
CREATE INDEX farmers_org_phone_idx ON farmers (organization_id, phone);
CREATE INDEX farmers_name_trgm_idx ON farmers USING gin (name_search gin_trgm_ops);

CREATE TABLE farms (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  farmer_id       uuid NOT NULL,
  name            text NOT NULL CHECK (length(trim(name)) > 0),
  area_hectares   numeric(10, 4) CHECK (area_hectares > 0),
  tree_count      int CHECK (tree_count >= 0),
  varieties       text[] NOT NULL DEFAULT '{}',
  latitude        double precision CHECK (latitude BETWEEN -90 AND 90),
  longitude       double precision CHECK (longitude BETWEEN -180 AND 180),
  -- GeoJSON Polygon/MultiPolygon in WGS84, validated by the API (EUDR: required >= 4 ha).
  boundary        jsonb,
  altitude_m      int CHECK (altitude_m BETWEEN 0 AND 6000),
  status          text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  CHECK ((latitude IS NULL) = (longitude IS NULL)),
  FOREIGN KEY (farmer_id, organization_id) REFERENCES farmers (id, organization_id)
);
CREATE INDEX farms_farmer_idx ON farms (farmer_id);

-- Append-only consent history; the latest row per type is the current consent.
CREATE TABLE farmer_consents (
  id              uuid PRIMARY KEY,
  organization_id uuid NOT NULL,
  farmer_id       uuid NOT NULL,
  consent_type    text NOT NULL CHECK (consent_type IN ('data_processing', 'sms', 'photo', 'data_sharing_buyers')),
  granted         boolean NOT NULL,
  method          text NOT NULL CHECK (method IN ('verbal', 'signed_form', 'app')),
  notes           text,
  recorded_by     uuid REFERENCES users (id),
  recorded_at     timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (farmer_id, organization_id) REFERENCES farmers (id, organization_id)
);
CREATE INDEX farmer_consents_farmer_idx ON farmer_consents (farmer_id, consent_type, recorded_at DESC);

CREATE TABLE farmer_merges (
  id               uuid PRIMARY KEY,
  organization_id  uuid NOT NULL,
  source_farmer_id uuid NOT NULL,
  target_farmer_id uuid NOT NULL,
  reason           text NOT NULL,
  data             jsonb NOT NULL DEFAULT '{}',
  merged_by        uuid REFERENCES users (id),
  merged_at        timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (source_farmer_id, organization_id) REFERENCES farmers (id, organization_id),
  FOREIGN KEY (target_farmer_id, organization_id) REFERENCES farmers (id, organization_id),
  CHECK (source_farmer_id <> target_farmer_id)
);

-- Row-level security: every table is tenant-scoped.
ALTER TABLE farmer_groups ENABLE ROW LEVEL SECURITY;
CREATE POLICY farmer_groups_tenant ON farmer_groups
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

ALTER TABLE farmer_number_counters ENABLE ROW LEVEL SECURITY;
CREATE POLICY farmer_number_counters_tenant ON farmer_number_counters
  USING (organization_id = app_org_id())
  WITH CHECK (organization_id = app_org_id());

ALTER TABLE farmers ENABLE ROW LEVEL SECURITY;
CREATE POLICY farmers_tenant ON farmers
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

ALTER TABLE farms ENABLE ROW LEVEL SECURITY;
CREATE POLICY farms_tenant ON farms
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

ALTER TABLE farmer_consents ENABLE ROW LEVEL SECURITY;
CREATE POLICY farmer_consents_tenant ON farmer_consents
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

ALTER TABLE farmer_merges ENABLE ROW LEVEL SECURITY;
CREATE POLICY farmer_merges_tenant ON farmer_merges
  USING (app_is_platform_admin() OR organization_id = app_org_id())
  WITH CHECK (app_is_platform_admin() OR organization_id = app_org_id());

GRANT SELECT, INSERT, UPDATE ON farmer_groups TO kawaa_app;
GRANT SELECT, INSERT, UPDATE ON farmer_number_counters TO kawaa_app;
GRANT SELECT, INSERT, UPDATE ON farmers TO kawaa_app;
GRANT SELECT, INSERT, UPDATE ON farms TO kawaa_app;
GRANT SELECT, INSERT ON farmer_consents TO kawaa_app; -- history is append-only
GRANT SELECT, INSERT ON farmer_merges TO kawaa_app;
