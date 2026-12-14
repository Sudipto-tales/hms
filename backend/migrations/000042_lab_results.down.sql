DROP TRIGGER final ON lab_orders;
DROP FUNCTION lab_order_rules();
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON lab_orders FOR EACH ROW EXECUTE FUNCTION lab_is_final();
ALTER TABLE lab_orders DROP COLUMN reported_at;
DROP TABLE lab_critical_acks;
DROP TABLE lab_results;
DROP FUNCTION lab_result_rules();
