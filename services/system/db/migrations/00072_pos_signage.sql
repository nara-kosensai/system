-- 模擬店のレジ（SPEC-21 21-FR-63）: サイネージ用の端末の用途を足す。売れた数だけを表示し、金額は出さない。
-- 用途の CHECK を作り直す（PostgreSQL の既定の名前 *_purpose_check）。
-- +goose Up
ALTER TABLE pos_device DROP CONSTRAINT pos_device_purpose_check;
ALTER TABLE pos_device ADD CONSTRAINT pos_device_purpose_check CHECK (purpose IN ('register', 'kitchen', 'display', 'signage'));
ALTER TABLE pos_device_pairing DROP CONSTRAINT pos_device_pairing_purpose_check;
ALTER TABLE pos_device_pairing ADD CONSTRAINT pos_device_pairing_purpose_check CHECK (purpose IN ('register', 'kitchen', 'display', 'signage'));

-- +goose Down
DELETE FROM pos_device WHERE purpose = 'signage';
DELETE FROM pos_device_pairing WHERE purpose = 'signage';
ALTER TABLE pos_device DROP CONSTRAINT pos_device_purpose_check;
ALTER TABLE pos_device ADD CONSTRAINT pos_device_purpose_check CHECK (purpose IN ('register', 'kitchen', 'display'));
ALTER TABLE pos_device_pairing DROP CONSTRAINT pos_device_pairing_purpose_check;
ALTER TABLE pos_device_pairing ADD CONSTRAINT pos_device_pairing_purpose_check CHECK (purpose IN ('register', 'kitchen', 'display'));
