ALTER TABLE customers DROP CONSTRAINT customers_phone_key;
ALTER TABLE customers DROP CONSTRAINT customers_mobile_check;
ALTER TABLE customers DROP CONSTRAINT customers_country_code_check;
UPDATE customers SET mobile = country_code || mobile;
ALTER TABLE customers DROP COLUMN country_code;
ALTER TABLE customers ADD CONSTRAINT customers_mobile_check CHECK (mobile ~ '^[0-9]{8,15}$');
ALTER TABLE customers ADD CONSTRAINT customers_mobile_key UNIQUE (mobile);
