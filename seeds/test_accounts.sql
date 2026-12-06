-- T67: conturi de test, câte unul pentru fiecare rol, cu parole cunoscute. DOAR PENTRU DEZVOLTARE.
-- Parola tuturor e AgriTest2026! (vezi seeds/README.md). Scriptul se poate rula oricând și de
-- oricâte ori: nu golește nimic, doar creează conturile sau le readuce la starea de mai jos
-- (rol, parolă, e-mail confirmat, fără schimbare de parolă obligatorie, cont activ).

CREATE TEMP TABLE test_accounts (
    email      TEXT PRIMARY KEY,
    role_code  TEXT NOT NULL,
    first_name TEXT NOT NULL,
    last_name  TEXT NOT NULL,
    phone      TEXT
) ON COMMIT DROP;

INSERT INTO test_accounts VALUES
    ('admin@agrierp.test',     'admin',    'Ana',    'Admin',     NULL),
    ('manager@agrierp.test',   'manager',  'Mihai',  'Manager',   '+40 700 000 001'),
    ('operator1@agrierp.test', 'operator', 'Ion',    'Operator',  '+40 700 000 011'),
    ('operator2@agrierp.test', 'operator', 'Vasile', 'Operator',  '+40 700 000 012'),
    ('operator3@agrierp.test', 'operator', 'Elena',  'Operator',  '+40 700 000 013'),
    -- T68: operator fără e-mail, intră cu telefonul 0700 000 014 (adresa tehnică nu e un login)
    ('operator-telefon@fara-email.local', 'operator', 'Petru', 'Telefon', '+40 700 000 014'),
    ('viewer@agrierp.test',    'viewer',   'Victor', 'Vizitator', NULL);

-- hash bcrypt (cost 12) pentru AgriTest2026!
INSERT INTO users (email, password_hash, role_id, email_confirmed, must_change_password, deleted_at)
SELECT t.email, '$2a$12$juhw.miLVlW2duhNrtMhCOBAXK.vTylnVU6bhJbWuJZqrJm2LOr8.', r.id, TRUE, FALSE, NULL
FROM test_accounts t
JOIN roles r ON r.code = t.role_code
ON CONFLICT (email) DO UPDATE SET
    password_hash        = EXCLUDED.password_hash,
    role_id              = EXCLUDED.role_id,
    email_confirmed      = TRUE,
    must_change_password = FALSE,
    deleted_at           = NULL,
    updated_at           = NOW();

INSERT INTO user_profiles (user_id, first_name, last_name, phone)
SELECT u.id, t.first_name, t.last_name, t.phone
FROM test_accounts t
JOIN users u ON u.email = t.email
ON CONFLICT (user_id) DO UPDATE SET
    first_name = EXCLUDED.first_name,
    last_name  = EXCLUDED.last_name,
    phone      = EXCLUDED.phone,
    updated_at = NOW();
