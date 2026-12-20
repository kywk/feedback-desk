-- Run once via psql as cluster administrator. Provision login credentials separately.
\set ON_ERROR_STOP on
CREATE ROLE receiver_migrator LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
CREATE ROLE receiver_app LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
CREATE DATABASE receiver;
REVOKE ALL ON DATABASE receiver FROM PUBLIC;
GRANT CONNECT ON DATABASE receiver TO receiver_migrator, receiver_app;
\connect receiver
ALTER DATABASE receiver SET timezone TO 'UTC';
ALTER SCHEMA public OWNER TO receiver_migrator;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO receiver_app;
