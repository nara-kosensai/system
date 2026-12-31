-- Drizzle の 0000〜0017 をつないだ baseline。生成: services/system/scripts/gen-baseline.sh（手で編集しない）
-- 既存の環境では hr migrate baseline で適用済みとして記録し、新しい環境では hr migrate up で作る。
-- +goose Up

-- ===== 0000_wakeful_northstar.sql =====
CREATE TYPE "public"."assignment_source" AS ENUM('auto', 'manual');
CREATE TYPE "public"."assignment_status" AS ENUM('draft', 'confirmed');
CREATE TYPE "public"."availability_type" AS ENUM('want', 'ok', 'ng');
CREATE TABLE "assignments" (
	"user_id" integer NOT NULL,
	"slot_id" integer NOT NULL,
	"source" "assignment_source" NOT NULL,
	"locked" boolean DEFAULT false NOT NULL,
	"status" "assignment_status" DEFAULT 'draft' NOT NULL,
	CONSTRAINT "assignments_user_id_slot_id_pk" PRIMARY KEY("user_id","slot_id")
);

CREATE TABLE "audit_logs" (
	"id" serial PRIMARY KEY NOT NULL,
	"actor_id" integer,
	"action" text NOT NULL,
	"target" text,
	"before" jsonb,
	"after" jsonb,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL
);

CREATE TABLE "availabilities" (
	"id" serial PRIMARY KEY NOT NULL,
	"user_id" integer NOT NULL,
	"department_id" integer,
	"starts_at" timestamp with time zone NOT NULL,
	"ends_at" timestamp with time zone NOT NULL,
	"type" "availability_type" NOT NULL
);

CREATE TABLE "departments" (
	"id" serial PRIMARY KEY NOT NULL,
	"name" text NOT NULL,
	CONSTRAINT "departments_name_unique" UNIQUE("name")
);

CREATE TABLE "settings" (
	"key" text PRIMARY KEY NOT NULL,
	"value" jsonb NOT NULL
);

CREATE TABLE "shift_slots" (
	"id" serial PRIMARY KEY NOT NULL,
	"department_id" integer NOT NULL,
	"starts_at" timestamp with time zone NOT NULL,
	"ends_at" timestamp with time zone NOT NULL,
	"min_people" integer DEFAULT 1 NOT NULL,
	"max_people" integer DEFAULT 1 NOT NULL
);

CREATE TABLE "user_roles" (
	"user_id" integer NOT NULL,
	"department_id" integer NOT NULL,
	"requires_availability" boolean DEFAULT true NOT NULL,
	"confirmed_at" timestamp with time zone,
	CONSTRAINT "user_roles_user_id_department_id_pk" PRIMARY KEY("user_id","department_id")
);

CREATE TABLE "users" (
	"id" serial PRIMARY KEY NOT NULL,
	"email" text NOT NULL,
	"name" text NOT NULL,
	"is_admin" boolean DEFAULT false NOT NULL,
	"target_minutes" integer,
	"max_minutes" integer,
	"first_login_confirmed_at" timestamp with time zone,
	CONSTRAINT "users_email_unique" UNIQUE("email")
);

ALTER TABLE "assignments" ADD CONSTRAINT "assignments_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;
ALTER TABLE "assignments" ADD CONSTRAINT "assignments_slot_id_shift_slots_id_fk" FOREIGN KEY ("slot_id") REFERENCES "public"."shift_slots"("id") ON DELETE cascade ON UPDATE no action;
ALTER TABLE "audit_logs" ADD CONSTRAINT "audit_logs_actor_id_users_id_fk" FOREIGN KEY ("actor_id") REFERENCES "public"."users"("id") ON DELETE set null ON UPDATE no action;
ALTER TABLE "availabilities" ADD CONSTRAINT "availabilities_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;
ALTER TABLE "availabilities" ADD CONSTRAINT "availabilities_department_id_departments_id_fk" FOREIGN KEY ("department_id") REFERENCES "public"."departments"("id") ON DELETE cascade ON UPDATE no action;
ALTER TABLE "shift_slots" ADD CONSTRAINT "shift_slots_department_id_departments_id_fk" FOREIGN KEY ("department_id") REFERENCES "public"."departments"("id") ON DELETE cascade ON UPDATE no action;
ALTER TABLE "user_roles" ADD CONSTRAINT "user_roles_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;
ALTER TABLE "user_roles" ADD CONSTRAINT "user_roles_department_id_departments_id_fk" FOREIGN KEY ("department_id") REFERENCES "public"."departments"("id") ON DELETE cascade ON UPDATE no action;

-- ===== 0001_amazing_whizzer.sql =====
ALTER TABLE "users" ADD COLUMN "availability_submitted_at" timestamp with time zone;

-- ===== 0002_aromatic_pride.sql =====
CREATE TABLE "post_members" (
	"post_id" integer NOT NULL,
	"user_id" integer NOT NULL,
	CONSTRAINT "post_members_post_id_user_id_pk" PRIMARY KEY("post_id","user_id")
);

CREATE TABLE "posts" (
	"id" serial PRIMARY KEY NOT NULL,
	"department_id" integer NOT NULL,
	"name" text NOT NULL,
	"restricted" boolean DEFAULT false NOT NULL,
	CONSTRAINT "posts_department_id_name_unique" UNIQUE("department_id","name")
);

ALTER TABLE "shift_slots" ADD COLUMN "post_id" integer;
-- 既存の枠は、部門ごとの既定の持ち場「全体」（誰でも可）に所属させる
INSERT INTO "posts" ("department_id", "name") SELECT DISTINCT "department_id", '全体' FROM "shift_slots";
UPDATE "shift_slots" s SET "post_id" = p."id" FROM "posts" p WHERE p."department_id" = s."department_id" AND p."name" = '全体';
ALTER TABLE "shift_slots" ALTER COLUMN "post_id" SET NOT NULL;
ALTER TABLE "post_members" ADD CONSTRAINT "post_members_post_id_posts_id_fk" FOREIGN KEY ("post_id") REFERENCES "public"."posts"("id") ON DELETE cascade ON UPDATE no action;
ALTER TABLE "post_members" ADD CONSTRAINT "post_members_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;
ALTER TABLE "posts" ADD CONSTRAINT "posts_department_id_departments_id_fk" FOREIGN KEY ("department_id") REFERENCES "public"."departments"("id") ON DELETE cascade ON UPDATE no action;
ALTER TABLE "shift_slots" ADD CONSTRAINT "shift_slots_post_id_posts_id_fk" FOREIGN KEY ("post_id") REFERENCES "public"."posts"("id") ON DELETE restrict ON UPDATE no action;

-- ===== 0003_unusual_iron_monger.sql =====
CREATE TABLE "assignment_runs" (
	"id" serial PRIMARY KEY NOT NULL,
	"status" text NOT NULL,
	"phase" text DEFAULT 'queued' NOT NULL,
	"started_by" integer,
	"started_at" timestamp with time zone DEFAULT now() NOT NULL,
	"finished_at" timestamp with time zone,
	"options" jsonb,
	"result" jsonb,
	"error" text
);

ALTER TABLE "assignment_runs" ADD CONSTRAINT "assignment_runs_started_by_users_id_fk" FOREIGN KEY ("started_by") REFERENCES "public"."users"("id") ON DELETE set null ON UPDATE no action;

-- ===== 0004_mysterious_nick_fury.sql =====
CREATE INDEX "assignments_slot_idx" ON "assignments" USING btree ("slot_id");
CREATE INDEX "assignments_status_idx" ON "assignments" USING btree ("status");
CREATE INDEX "audit_logs_actor_idx" ON "audit_logs" USING btree ("actor_id");
CREATE INDEX "availabilities_user_idx" ON "availabilities" USING btree ("user_id");
CREATE INDEX "shift_slots_department_starts_idx" ON "shift_slots" USING btree ("department_id","starts_at");
CREATE INDEX "shift_slots_post_idx" ON "shift_slots" USING btree ("post_id");
CREATE INDEX "user_roles_department_idx" ON "user_roles" USING btree ("department_id");

-- ===== 0005_glamorous_veda.sql =====
CREATE TABLE "scope_settings" (
	"scope_type" text NOT NULL,
	"scope_id" integer NOT NULL,
	"opens_at" timestamp with time zone,
	"closes_at" timestamp with time zone,
	"days" text[],
	CONSTRAINT "scope_settings_scope_type_scope_id_pk" PRIMARY KEY("scope_type","scope_id")
);


-- ===== 0006_glorious_ser_duncan.sql =====
CREATE TABLE "buddycom_accounts" (
	"student_no" text PRIMARY KEY NOT NULL,
	"display_name" text NOT NULL,
	"org_name" text,
	"role_name" text,
	"email" text,
	"password_enc" bytea NOT NULL,
	"imported_at" timestamp with time zone NOT NULL,
	"first_viewed_at" timestamp with time zone
);

CREATE TABLE "buddycom_periods" (
	"department_id" integer PRIMARY KEY NOT NULL,
	"opens_at" timestamp with time zone,
	"closes_at" timestamp with time zone
);

ALTER TABLE "users" ADD COLUMN "student_no" text;
ALTER TABLE "buddycom_periods" ADD CONSTRAINT "buddycom_periods_department_id_departments_id_fk" FOREIGN KEY ("department_id") REFERENCES "public"."departments"("id") ON DELETE cascade ON UPDATE no action;
-- 既存ユーザーの学籍番号をメールアドレスから埋める（studentNoFromEmail と同じ規則）
UPDATE "users" SET "student_no" = substring("email" from '^[A-Za-z]+([0-9]+)@nara\.kosen-ac\.jp$');
ALTER TABLE "users" ADD CONSTRAINT "users_student_no_unique" UNIQUE("student_no");

-- ===== 0007_unique_nomad.sql =====
CREATE TABLE "map_markers" (
	"id" serial PRIMARY KEY NOT NULL,
	"kind" text NOT NULL,
	"label" text NOT NULL,
	"lng" double precision NOT NULL,
	"lat" double precision NOT NULL,
	"building_id" text,
	"level" integer,
	"color" text,
	"post_id" integer,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_by" integer
);

ALTER TABLE "map_markers" ADD CONSTRAINT "map_markers_post_id_posts_id_fk" FOREIGN KEY ("post_id") REFERENCES "public"."posts"("id") ON DELETE set null ON UPDATE no action;
ALTER TABLE "map_markers" ADD CONSTRAINT "map_markers_updated_by_users_id_fk" FOREIGN KEY ("updated_by") REFERENCES "public"."users"("id") ON DELETE set null ON UPDATE no action;

-- ===== 0008_brave_ma_gnuci.sql =====
ALTER TABLE "departments" ADD COLUMN "activated_at" timestamp with time zone;
ALTER TABLE "users" ADD COLUMN "activated_at" timestamp with time zone;
-- 今ログインできている人は、このまま有効にしておく（これ以降に登録した人は、有効化するまでログインできない）
UPDATE "users" SET "activated_at" = now();


-- ===== 0009_low_swordsman.sql =====
ALTER TABLE "users" ADD COLUMN "admin_since" timestamp with time zone;
-- 今の管理者は、操作履歴に「管理者にした」記録があればその日時から。記録がない人（最初から管理者）は、すべての履歴を見られる
UPDATE "users" u SET "admin_since" = COALESCE(
  (SELECT min(a."created_at") FROM "audit_logs" a
   WHERE a."target" = 'user:' || u."id"
     AND (a."after"->>'isAdmin') = 'true'
     AND COALESCE(a."before"->>'isAdmin', 'false') <> 'true'),
  'epoch'::timestamptz
) WHERE u."is_admin";


-- ===== 0010_redundant_bloodstrike.sql =====
CREATE TYPE "public"."role_kind" AS ENUM('general', 'manager');
ALTER TABLE "user_roles" ADD COLUMN "kind" "role_kind" DEFAULT 'general' NOT NULL;

-- ===== 0011_exotic_vector.sql =====
ALTER TABLE "user_roles" ADD COLUMN "position" text;

-- ===== 0012_minor_tarot.sql =====
CREATE TABLE "department_units" (
	"id" serial PRIMARY KEY NOT NULL,
	"department_id" integer NOT NULL,
	"name" text NOT NULL,
	CONSTRAINT "department_units_department_id_name_unique" UNIQUE("department_id","name")
);

ALTER TABLE "user_roles" ADD COLUMN "unit_id" integer;
ALTER TABLE "department_units" ADD CONSTRAINT "department_units_department_id_departments_id_fk" FOREIGN KEY ("department_id") REFERENCES "public"."departments"("id") ON DELETE cascade ON UPDATE no action;
ALTER TABLE "user_roles" ADD CONSTRAINT "user_roles_unit_id_department_units_id_fk" FOREIGN KEY ("unit_id") REFERENCES "public"."department_units"("id") ON DELETE restrict ON UPDATE no action;

-- ===== 0013_minor_tenebrous.sql =====
CREATE TABLE "post_departments" (
	"post_id" integer NOT NULL,
	"department_id" integer NOT NULL,
	CONSTRAINT "post_departments_post_id_department_id_pk" PRIMARY KEY("post_id","department_id")
);

ALTER TABLE "post_departments" ADD CONSTRAINT "post_departments_post_id_posts_id_fk" FOREIGN KEY ("post_id") REFERENCES "public"."posts"("id") ON DELETE cascade ON UPDATE no action;
ALTER TABLE "post_departments" ADD CONSTRAINT "post_departments_department_id_departments_id_fk" FOREIGN KEY ("department_id") REFERENCES "public"."departments"("id") ON DELETE cascade ON UPDATE no action;
CREATE INDEX "post_departments_department_idx" ON "post_departments" USING btree ("department_id");

-- ===== 0014_hard_rogue.sql =====
ALTER TABLE "buddycom_accounts" ADD COLUMN "login_id" text;

-- ===== 0015_chief_spacker_dave.sql =====
CREATE TABLE "user_identities" (
	"user_id" integer PRIMARY KEY NOT NULL,
	"tid" text NOT NULL,
	"oid" text NOT NULL,
	"bound_at" timestamp with time zone DEFAULT now() NOT NULL
);

ALTER TABLE "user_identities" ADD CONSTRAINT "user_identities_user_id_users_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."users"("id") ON DELETE cascade ON UPDATE no action;

-- ===== 0016_overrated_mysterio.sql =====
CREATE TABLE "buddycom_groups" (
	"id" serial PRIMARY KEY NOT NULL,
	"group_id" text NOT NULL,
	"display_name" text NOT NULL,
	"target" jsonb NOT NULL,
	"mandatory" boolean DEFAULT false NOT NULL,
	"registered_at" timestamp with time zone,
	CONSTRAINT "buddycom_groups_group_id_unique" UNIQUE("group_id")
);

ALTER TABLE "buddycom_accounts" ADD COLUMN "registered_at" timestamp with time zone;
-- 今あるアカウントは、Buddycom の CSV から取り込んだもの（＝作成済み）
UPDATE "buddycom_accounts" SET "registered_at" = "imported_at";


-- ===== 0017_managers_in_shift.sql =====
-- 幹部（旧・管理監督者）もシフト管理の対象になる。切り替え時点では、既存の幹部は希望入力を「不要」のままにする
-- （これまで幹部は不要に固定されていた。必要な人だけ、管理者がユーザー画面で「希望入力が必要」にする）
UPDATE "user_roles" SET "requires_availability" = false WHERE "kind" = 'manager';


-- +goose Down
-- baseline は戻せない
SELECT 1;
