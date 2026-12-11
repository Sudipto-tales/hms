-- Local and test databases only: elsewhere each role gets its own secret password.
ALTER ROLE hms_app LOGIN PASSWORD 'hms_app';
ALTER ROLE hms_admin LOGIN PASSWORD 'hms_admin';
