DROP TABLE application_events;
DROP FUNCTION prevent_application_event_change();
DROP TABLE applications;
ALTER TABLE cover_letters DROP CONSTRAINT cover_letters_id_resume_id_key;
ALTER TABLE resumes
    DROP CONSTRAINT resumes_id_candidate_id_job_id_key,
    DROP COLUMN reviewed_at,
    DROP COLUMN review_status;
