REVOKE SELECT ON schema_migrations FROM hms_admin;
DROP TABLE job_runs;
DROP TABLE alerts;
DROP FUNCTION checkpoint_partitions(integer, integer);
DROP TABLE checkpoint_results;
DROP TABLE checkpoints;
