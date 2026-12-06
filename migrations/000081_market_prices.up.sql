-- T82: prețurile de piață ale culturilor și cursul euro, preluate zilnic din surse publice și
-- salvate aici, ca graficele să nu depindă de disponibilitatea surselor.

-- Prețul săptămânal al unui produs pe piața de referință (portalul agroalimentar al Comisiei
-- Europene, media națională a României), în euro pe tonă.
CREATE TABLE market_prices (
    id          BIGSERIAL PRIMARY KEY,
    -- produsul de piață: wheat, corn, barley, rapeseed, sunflower, soy (codurile culturilor)
    product     VARCHAR(40) NOT NULL,
    week_start  DATE NOT NULL,
    week_end    DATE NOT NULL,
    price_eur   NUMERIC(12, 2) NOT NULL CONSTRAINT market_prices_price_check CHECK (price_eur > 0),
    source      VARCHAR(80) NOT NULL,
    fetched_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT market_prices_week_check CHECK (week_end >= week_start),
    CONSTRAINT market_prices_unique UNIQUE (product, week_start)
);

-- Cursul oficial BNM: câți lei moldovenești (MDL) face un euro în ziua dată.
CREATE TABLE exchange_rates (
    rate_date   DATE PRIMARY KEY,
    eur_mdl     NUMERIC(12, 4) NOT NULL CONSTRAINT exchange_rates_rate_check CHECK (eur_mdl > 0),
    fetched_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
