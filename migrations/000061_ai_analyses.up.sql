-- T24: analiza AI a consumurilor și costurilor. Fiecare analiză se salvează (date trimise, răspuns,
-- tokeni, cost), ca să poată fi redeschisă fără o cerere nouă, plătită, către model.
CREATE TABLE ai_analyses (
    id                 BIGSERIAL PRIMARY KEY,
    season_id          BIGINT NOT NULL REFERENCES seasons(id) ON DELETE CASCADE,
    analysis_type      VARCHAR(40) NOT NULL
        CONSTRAINT ai_analyses_type_check
        CHECK (analysis_type IN ('optimizare_consumuri', 'comparatie_sezoane', 'comparatie_parcele')),
    -- nivelul ales în interfață (raport standard / premium) și modelul care a răspuns efectiv
    tier               VARCHAR(20) NOT NULL CONSTRAINT ai_analyses_tier_check CHECK (tier IN ('standard', 'premium')),
    model              VARCHAR(80) NOT NULL,
    input_data         JSONB NOT NULL,
    result             JSONB NOT NULL,
    input_tokens       INTEGER NOT NULL DEFAULT 0,
    output_tokens      INTEGER NOT NULL DEFAULT 0,
    cache_read_tokens  INTEGER NOT NULL DEFAULT 0,
    cache_write_tokens INTEGER NOT NULL DEFAULT 0,
    -- NULL când modelul care a răspuns nu are preț cunoscut în aplicație
    cost_usd           NUMERIC(10, 4),
    duration_ms        INTEGER NOT NULL DEFAULT 0,
    created_by         BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX ai_analyses_season_idx ON ai_analyses (season_id, created_at DESC);
