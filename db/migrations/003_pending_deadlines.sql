-- The bounded recovery scan should not visit completed job history.
CREATE INDEX open_job_deadlines ON jobs(deadline,run_id) WHERE NOT done;
