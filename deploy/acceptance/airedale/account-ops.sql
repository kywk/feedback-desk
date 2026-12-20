-- Synthetic DBA provisioning, outside V1. Grant group membership only after
-- the acceptance entry point proves that this login cannot bootstrap yet.
\getenv ops_password AIREDALE_OPS_PASSWORD
BEGIN;
SET LOCAL log_statement = 'none';
SET LOCAL log_min_duration_statement = -1;
SET LOCAL log_min_error_statement = 'panic';
SET LOCAL password_encryption = 'scram-sha-256';
CREATE ROLE airedale_account_ops NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE
    NOINHERIT NOREPLICATION NOBYPASSRLS;
CREATE ROLE airedale_qa_ops LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE
    NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD :'ops_password';
GRANT CONNECT ON DATABASE airedale TO airedale_qa_ops;
COMMIT;
