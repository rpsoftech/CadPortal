-- A customer's phone is kept as two parts: the country code (digits, no +) and the number without
-- it. WhatsApp gets the two joined (919876543210). One customer per country code and number.
ALTER TABLE customers ADD COLUMN country_code text NOT NULL DEFAULT '91';

-- Rows saved before this held the code and number together. Indian mobiles split by rule; the few
-- other codes the portal knows split by prefix; anything else stops the migration so nobody's
-- number is split wrongly.
UPDATE customers SET mobile = substr(mobile, 3) WHERE mobile ~ '^91[6-9][0-9]{9}$';
UPDATE customers c SET country_code = k.code, mobile = substr(c.mobile, length(k.code) + 1)
FROM (VALUES ('1'), ('44'), ('61'), ('65'), ('60'), ('66'), ('94'), ('27'), ('971'), ('977'), ('974'),
             ('973'), ('966'), ('968'), ('965'), ('880'), ('852'), ('254')) AS k(code)
WHERE length(c.mobile) > 10 AND c.mobile LIKE k.code || '%';
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM customers WHERE length(mobile) > 10 OR (country_code = '91' AND mobile !~ '^[6-9][0-9]{9}$')) THEN
        RAISE EXCEPTION 'some customer numbers could not be split into country code and number: fix them, then run this again';
    END IF;
END $$;

ALTER TABLE customers DROP CONSTRAINT customers_mobile_key;
ALTER TABLE customers DROP CONSTRAINT customers_mobile_check;
ALTER TABLE customers ADD CONSTRAINT customers_country_code_check CHECK (country_code ~ '^[1-9][0-9]{0,3}$');
ALTER TABLE customers ADD CONSTRAINT customers_mobile_check CHECK (
    mobile ~ '^[1-9][0-9]{3,13}$' AND length(country_code) + length(mobile) BETWEEN 8 AND 15
    AND (country_code <> '91' OR mobile ~ '^[6-9][0-9]{9}$'));
ALTER TABLE customers ADD CONSTRAINT customers_phone_key UNIQUE (country_code, mobile);
