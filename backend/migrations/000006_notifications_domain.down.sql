DROP TABLE notifications;
DROP TABLE notification_preferences;
DROP INDEX idx_applications_deadline;
ALTER TABLE applications DROP COLUMN deadline_at;
