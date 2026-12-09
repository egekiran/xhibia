-- Initialize isolated PostgreSQL databases on first container startup.
-- Each microservice owns a dedicated database and never accesses another service's store.
-- Using psql \gexec ensures idempotent creation without failing if a database already exists.

SELECT 'CREATE DATABASE xhibia_auth'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'xhibia_auth')\gexec

SELECT 'CREATE DATABASE xhibia_event'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'xhibia_event')\gexec

SELECT 'CREATE DATABASE xhibia_ticketing'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'xhibia_ticketing')\gexec

SELECT 'CREATE DATABASE xhibia_payment'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'xhibia_payment')\gexec

-- Dedicated non-superuser, NOBYPASSRLS role used for transaction-scoped RLS enforcement in event-service.
SELECT 'CREATE ROLE xhibia_event_app NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS'
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'xhibia_event_app')\gexec
