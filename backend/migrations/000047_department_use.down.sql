DROP TABLE item_usage_lines, item_usages, item_issues, item_request_lines, item_requests, dept_sequences;
DROP FUNCTION item_usage_rules();
ALTER TABLE charges DROP CONSTRAINT charges_source_check;
ALTER TABLE charges ADD CONSTRAINT charges_source_check CHECK (source IN ('consultation', 'tariff', 'rebill', 'lab', 'radiology', 'pharmacy', 'bed'));
ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_kind_check;
ALTER TABLE stock_movements ADD CONSTRAINT stock_movements_kind_check CHECK (kind IN ('receive', 'opening', 'transfer_out', 'transfer_in',
    'adjust', 'count', 'write_off', 'supplier_return', 'sale', 'sale_return'));
ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_ref_type_check;
ALTER TABLE stock_movements ADD CONSTRAINT stock_movements_ref_type_check CHECK (ref_type IN ('grn', 'transfer', 'adjustment', 'supplier_return', 'pharmacy_sale', 'sale_return'));
