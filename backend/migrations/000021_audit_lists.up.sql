-- The audit pages list newest first, filtered by person, target or action (step 10).
CREATE INDEX platform_audit_newest ON platform_audit_log (at DESC, seq DESC);
CREATE INDEX platform_audit_by_target ON platform_audit_log (target_type, target_id, at DESC);
CREATE INDEX platform_audit_by_user ON platform_audit_log (user_id, at DESC);
CREATE INDEX platform_audit_by_action ON platform_audit_log (action text_pattern_ops, at DESC);
CREATE INDEX tenant_audit_newest ON tenant_audit_log (tenant_id, at DESC, seq DESC);
CREATE INDEX tenant_audit_by_user ON tenant_audit_log (tenant_id, user_id, at DESC);
CREATE INDEX tenant_audit_by_action ON tenant_audit_log (tenant_id, action text_pattern_ops, at DESC);
