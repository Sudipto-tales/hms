DROP FUNCTION IF EXISTS pharmacy_sale_is_final() CASCADE;
DROP TABLE IF EXISTS h1_register, held_bills, sale_return_lines, pharmacy_payments, sale_returns, pharmacy_sale_lines,
    pharmacy_sales, rx_sends, pharmacy_sequences, pharmacies;
ALTER TABLE charges DROP CONSTRAINT charges_source_check;
ALTER TABLE charges ADD CONSTRAINT charges_source_check CHECK (source IN ('consultation', 'tariff', 'rebill', 'lab', 'radiology'));
ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_kind_check;
ALTER TABLE stock_movements ADD CONSTRAINT stock_movements_kind_check CHECK (kind IN ('receive', 'opening', 'transfer_out', 'transfer_in',
    'adjust', 'count', 'write_off', 'supplier_return'));
ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_ref_type_check;
ALTER TABLE stock_movements ADD CONSTRAINT stock_movements_ref_type_check CHECK (ref_type IN ('grn', 'transfer', 'adjustment', 'supplier_return'));
