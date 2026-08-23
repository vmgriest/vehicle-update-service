-- The whole database schema. Applied automatically every time the app starts.
--
-- Every statement uses IF NOT EXISTS, so running it repeatedly is harmless.
-- That is why there is no migration tool here: for a project this size, one
-- idempotent file is easier to read than a versioned migration system.

CREATE TABLE IF NOT EXISTS vehicles (
    vin              TEXT PRIMARY KEY CHECK (btrim(vin) <> ''),
    model            TEXT NOT NULL,
    software_version TEXT NOT NULL
);

-- Feature codes get their own table instead of being a text[] column on
-- vehicles. Two things fall out of that for free:
--   * the "5 chars, uppercase + digits, at least one of each" rule is a CHECK,
--     so the database enforces it for every writer;
--   * "is this code known?" is a primary-key lookup, which is exactly the
--     check we need when validating a campaign's target codes.
CREATE TABLE IF NOT EXISTS feature_codes (
    code TEXT PRIMARY KEY
         CHECK (code ~ '^[A-Z0-9]{5}$' AND code ~ '[A-Z]' AND code ~ '[0-9]')
);

-- Which codes are on which vehicles. The primary key is the pair, so seeding
-- the same vehicle twice cannot create a duplicate association.
CREATE TABLE IF NOT EXISTS vehicle_feature_codes (
    vin  TEXT NOT NULL REFERENCES vehicles(vin)       ON DELETE CASCADE,
    code TEXT NOT NULL REFERENCES feature_codes(code) ON DELETE RESTRICT,
    PRIMARY KEY (vin, code)
);

-- The primary key above indexes (vin, code), which answers "codes of this
-- vehicle". Targeting asks the reverse -- "vehicles with this code" -- so that
-- direction needs its own index.
CREATE INDEX IF NOT EXISTS vehicle_feature_codes_code_idx
    ON vehicle_feature_codes (code);

-- The non-empty CHECKs mirror what validate.go enforces on the way in. The
-- application is the friendly gate (it explains which field is wrong); these
-- are the backstop, so a bad row cannot arrive by any other route.
CREATE TABLE IF NOT EXISTS campaigns (
    id             TEXT PRIMARY KEY CHECK (btrim(id) <> ''),
    name           TEXT NOT NULL    CHECK (btrim(name) <> ''),
    target_version TEXT NOT NULL    CHECK (btrim(target_version) <> ''),
    status         TEXT NOT NULL DEFAULT 'DRAFT'
                        CHECK (status IN ('DRAFT', 'ACTIVE')),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Duplicate target codes in one request collapse into a single row here,
-- because the primary key is the pair.
CREATE TABLE IF NOT EXISTS campaign_target_feature_codes (
    campaign_id TEXT NOT NULL REFERENCES campaigns(id)       ON DELETE CASCADE,
    code        TEXT NOT NULL REFERENCES feature_codes(code) ON DELETE RESTRICT,
    PRIMARY KEY (campaign_id, code)
);

-- Which vehicles are in which campaign. The primary key is the whole answer to
-- "never add the same vehicle twice, including when it was already assigned by
-- feature-code targeting".
CREATE TABLE IF NOT EXISTS campaign_vehicles (
    campaign_id TEXT NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE,
    vin         TEXT NOT NULL REFERENCES vehicles(vin) ON DELETE CASCADE,
    PRIMARY KEY (campaign_id, vin)
);
