DROP TABLE IF EXISTS field_operation_sessions;
ALTER TABLE field_operations DROP COLUMN IF EXISTS progress_percent;
ALTER TABLE user_profiles DROP COLUMN IF EXISTS work_hours_per_day;
