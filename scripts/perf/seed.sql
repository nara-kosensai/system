-- 性能計測用のデータ（scripts/perf/seed.sh）。5部門・100人・3日分の枠と希望。
BEGIN;
DO $$ BEGIN
  IF EXISTS (SELECT 1 FROM users) THEN
    RAISE EXCEPTION 'データが既にあります。空のデータベースで実行してください。';
  END IF;
END $$;

CREATE TEMP TABLE d ON COMMIT DROP AS
  SELECT i, name FROM unnest(ARRAY['総務部', '模擬店部', 'デコレ部', '展示部', '放送部']) WITH ORDINALITY AS t(name, i);
INSERT INTO departments (name) SELECT name FROM d ORDER BY i;

INSERT INTO users (email, name, is_admin, activated_at, first_login_confirmed_at)
  VALUES ('admin@example.test', '管理者', true, now(), now());
INSERT INTO users (email, name, target_minutes, max_minutes, activated_at, first_login_confirmed_at)
  SELECT 'u' || i || '@example.test', 'ユーザー' || i, 360, 480, now(), now() FROM generate_series(0, 99) i;

-- 人ごとに1部門。5人に1人は、次の部門も掛け持ちする
CREATE TEMP TABLE m ON COMMIT DROP AS
  SELECT i, u.id AS user_id FROM generate_series(0, 99) i JOIN users u ON u.email = 'u' || i || '@example.test';
INSERT INTO user_roles (user_id, department_id, requires_availability)
  SELECT m.user_id, dep.id, true
    FROM m JOIN d ON d.i = m.i % 5 + 1 OR (m.i % 5 = 0 AND d.i = 2)
    JOIN departments dep ON dep.name = d.name;

INSERT INTO posts (department_id, name) SELECT dep.id, n FROM departments dep, unnest(ARRAY['全体', '受付']) n;
-- 9:00〜18:00（日本時間）を90分ごと
INSERT INTO shift_slots (department_id, post_id, starts_at, ends_at, min_people, max_people)
  SELECT p.department_id, p.id, s, s + interval '90 minutes', 3, 5
    FROM posts p, generate_series(0, 2) day, generate_series(0, 5) n,
         LATERAL (SELECT timestamptz '2026-11-01 00:00Z' + day * interval '1 day' + n * interval '90 minutes' AS s) t;

INSERT INTO availabilities (user_id, department_id, type, starts_at, ends_at)
  SELECT m.user_id, NULL, 'ng'::availability_type, t + interval '3 hours', t + interval '4 hours'
    FROM m, generate_series(timestamptz '2026-11-01 00:00Z', '2026-11-03 00:00Z', '1 day') t
  UNION ALL
  SELECT m.user_id, dep.id, 'want', t, t + interval '2 hours'
    FROM m JOIN d ON d.i = m.i % 5 + 1 JOIN departments dep ON dep.name = d.name,
         generate_series(timestamptz '2026-11-01 00:00Z', '2026-11-03 00:00Z', '1 day') t;
COMMIT;
SELECT '投入しました: ユーザー ' || (SELECT count(*) FROM users) || ' 人、枠 ' || (SELECT count(*) FROM shift_slots)
    || ' 件、希望 ' || (SELECT count(*) FROM availabilities) || ' 件' AS result;
