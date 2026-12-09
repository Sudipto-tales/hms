-- Step 01: database groundwork. Tenant tables arrive in step 02.
CREATE EXTENSION IF NOT EXISTS pgcrypto;  -- gen_random_uuid()
CREATE EXTENSION IF NOT EXISTS citext;    -- case-insensitive email / subdomain
