-- 領収書（計画書「領収書の登録と読み取り」「提出のまとまり」）。
-- 登録は部長・委員長などが行い、会計が確定すると番号が付き、確定した支出だけが予算から引かれる。
-- 明細（品名・数量・単価・金額）は行ごとに持ち、明細と送料などの和が合計と合わなければ登録できない（アプリ側で検算する）。
-- +goose Up
CREATE TABLE accounting_receipt (
  id               uuid PRIMARY KEY,
  fiscal_year_id   uuid NOT NULL REFERENCES fiscal_year (id) ON DELETE CASCADE,
  source           text NOT NULL CHECK (source IN ('committee_fee', 'reserve', 'sponsor_aid')),
  dept_id          uuid NOT NULL REFERENCES department (id),
  -- 立て替えた人（宛名の人）
  payer_person_id  uuid NOT NULL REFERENCES person (id),
  payee            text NOT NULL DEFAULT '' CHECK (char_length(payee) <= 200),
  -- 宛名（領収書の「様」の前の名前）と書類の種類（領収書・請求書・その他）
  addressee        text NOT NULL DEFAULT '' CHECK (char_length(addressee) <= 200),
  document_kind    text NOT NULL DEFAULT 'receipt' CHECK (document_kind IN ('receipt', 'invoice', 'other')),
  purchased_on     date,
  -- 払い方: 立替（学生会）・請求書払い（学生会）・後援会の現金
  payment_kind     text NOT NULL CHECK (payment_kind IN ('advance', 'invoice', 'cash_fund')),
  -- 下書きの間は 0 でよい（確定するまでに 0 より大きくする。アプリで確かめる）
  amount_yen       bigint NOT NULL DEFAULT 0 CHECK (amount_yen >= 0),
  -- 原本が紙か PDF か。紙の原本は会計が受け取ったかを記録する
  original_kind    text NOT NULL CHECK (original_kind IN ('paper', 'pdf')),
  paper_received   boolean NOT NULL DEFAULT false,
  -- 領収書の PDF（紙の原本はスキャンしたもの）。ファイルの保存は既存の files を使う
  file_id          uuid REFERENCES file_object (id),
  -- draft: 下書き（まだ提出していない）。submitted: 確認待ち（提出した）。returned: 差し戻し（理由つき。直して出し直す）。confirmed: 確定
  status           text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'submitted', 'returned', 'confirmed')),
  return_reason    text CHECK (char_length(return_reason) <= 500),
  submitted_by     uuid REFERENCES person (id),
  submitted_at     timestamptz,
  receipt_no       integer,
  created_by       uuid NOT NULL REFERENCES person (id),
  created_at       timestamptz NOT NULL,
  confirmed_by     uuid REFERENCES person (id),
  confirmed_at     timestamptz,
  UNIQUE (fiscal_year_id, receipt_no),
  CHECK ((status = 'confirmed') = (receipt_no IS NOT NULL)),
  CHECK ((status = 'confirmed') = (confirmed_by IS NOT NULL)),
  CHECK ((status = 'confirmed') = (confirmed_at IS NOT NULL)),
  CHECK (status <> 'returned' OR return_reason IS NOT NULL)
);
ALTER TABLE accounting_receipt ENABLE ROW LEVEL SECURITY;
CREATE POLICY accounting_receipt_bypass ON accounting_receipt USING (app_bypass());

CREATE TABLE accounting_receipt_line (
  receipt_id       uuid NOT NULL REFERENCES accounting_receipt (id) ON DELETE CASCADE,
  seq              integer NOT NULL CHECK (seq > 0),
  -- 品物・送料・値引き・ポイント・消費税（品物以外は数量と単価を空にできる）
  kind             text NOT NULL CHECK (kind IN ('item', 'shipping', 'discount', 'point', 'tax')),
  name             text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
  quantity         numeric(12, 3),
  unit_price_yen   bigint,
  amount_yen       bigint NOT NULL,
  -- 明細ごとの部署（空なら領収書の部署）
  dept_id          uuid REFERENCES department (id),
  PRIMARY KEY (receipt_id, seq),
  CHECK (kind <> 'item' OR (quantity IS NOT NULL AND quantity > 0 AND unit_price_yen IS NOT NULL))
);
ALTER TABLE accounting_receipt_line ENABLE ROW LEVEL SECURITY;
CREATE POLICY accounting_receipt_line_bypass ON accounting_receipt_line USING (app_bypass());

-- 確定した支出は、どの領収書から来たかを持つ（部署ごとに分けると、1つの領収書から複数の支出になる）
ALTER TABLE accounting_spend ADD COLUMN receipt_id uuid REFERENCES accounting_receipt (id);

-- +goose Down
ALTER TABLE accounting_spend DROP COLUMN receipt_id;
DROP TABLE accounting_receipt_line;
DROP TABLE accounting_receipt;
