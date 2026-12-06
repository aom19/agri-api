DROP INDEX IF EXISTS user_profiles_phone_key_unique;
ALTER TABLE user_profiles DROP COLUMN IF EXISTS phone_key;
DROP FUNCTION IF EXISTS phone_key(TEXT);
