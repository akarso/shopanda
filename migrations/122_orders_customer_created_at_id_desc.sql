-- Product-page owned-card paging reads newest orders for one customer.
CREATE INDEX IF NOT EXISTS idx_orders_customer_created_at_id_desc
    ON orders (customer_id, created_at DESC, id DESC);
