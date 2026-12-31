#!/usr/bin/env bash
# Local development setup (run once; safe to re-run; invoked from `make dev-setup`).
#
#   1. go.work (`make gowork`)
#   2. .env.local (create from .env.example if missing; only add missing keys, never overwrite existing values)
#   3. Dev RP keys (.dev/keys; only create missing ones; already in .gitignore)
#   4. Create and migrate the Kosensai ID (accounts) DB
#   5. Migrate the KOS DB and seed dev data (`pnpm db:seed` only when no users exist)
#   6. Migrate KOS people into Kosensai ID (`import-legacy`; preserves IDs so KOS login continues to work)
#   7. Dev admin (`DEV_ADMIN_EMAIL`, defaults to seeded `admin1@example.test`)
#   8. Register OIDC clients for the KOS RP (`hr-system`), internal API (`hr-service`) and the POS RP (`pos`) if not already present
#
# Requires: go, pnpm, openssl, and (psql or docker compose postgres). Start the DB first with `docker compose up -d`.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

ENV_FILE="$ROOT/.env.local"
KEYS_DIR="$ROOT/.dev/keys"
DEV_ADMIN_EMAIL="${DEV_ADMIN_EMAIL:-admin1@example.test}"
# POS の開発の origin（pos-ui の Vite。packages/pos-ui の vite.config の port と同じ）と、POS の口の待ち受け先
POS_DEV_ORIGIN="http://localhost:3010"
POS_DEV_LISTEN="http://localhost:3003"

log() { printf '==> %s\n' "$*"; }
die() { printf 'dev-setup: %s\n' "$*" >&2; exit 1; }

for c in go pnpm openssl; do
  command -v "$c" >/dev/null 2>&1 || die "$c not found"
done

# --- 1. go.work ---------------------------------------------------------------
log "go.work"
make -s gowork

# --- 2. .env.local ------------------------------------------------------------
if [ ! -f "$ENV_FILE" ]; then
  cp "$ROOT/.env.example" "$ENV_FILE"
  log "created .env.local from .env.example"
fi

# Whether KEY has a non-comment, non-empty value
env_has() { grep -Eq "^$1=.+" "$ENV_FILE"; }
# Append KEY=VALUE only if missing. Callers quote VALUE (supports multi-line PEMs).
env_default() {
  if env_has "$1"; then return 0; fi
  if ! grep -q "^# --- make dev-setup" "$ENV_FILE"; then
    printf '\n# --- make dev-setup ---\n' >> "$ENV_FILE"
  fi
  printf '%s=%s\n' "$1" "$2" >> "$ENV_FILE"
  log "added $1 to .env.local "
}

# Read existing DATABASE_URL (KOS DB) from .env.local; fall back to compose default
HR_DB_URL="$(grep -E '^DATABASE_URL=' "$ENV_FILE" | tail -1 | cut -d= -f2- || true)"
HR_DB_URL="${HR_DB_URL:-postgres://hr:hr@localhost:5432/hr}"
PG_BASE="$(printf '%s' "$HR_DB_URL" | sed -E 's#\?.*$##; s#/[^/]*$##')"

# Dev RP keys (PEM and JWK Set); only create missing ones
log "Dev RP keys ($KEYS_DIR)"
(cd "$ROOT/services/system" && go run ./cmd/hr dev-keys "$KEYS_DIR")

# Insert PEM into .env.local as a single quoted line (preserves newlines; readable by bash and Node)
pem_quoted() { printf '"%s"' "$(cat "$1")"; }

env_default AUTH_URL "http://localhost:3000"
env_default SMTP_URL "smtp://localhost:1025"
env_default ACCOUNTS_DEV_LOGIN "true"
env_default AUTH_SECRET "$(openssl rand -base64 32)"
env_default ACCOUNTS_DATABASE_URL "${PG_BASE}/accounts?sslmode=disable"
env_default ID_PUBLIC_ORIGIN "http://localhost:3002"
env_default WEBAUTHN_RP_ID "localhost"
env_default ACCOUNTS_RETURN_ORIGINS "http://localhost:3000"
env_default SYSTEM_EVENTS_URL "http://localhost:3001/internal/account-events"
env_default SYSTEM_OIDC_CLIENT_ID "hr-system"
env_default SYSTEM_SERVICE_CLIENT_ID "hr-service"
env_default ACCOUNTS_ISSUER "http://localhost:3002"
env_default ACCOUNTS_INTERNAL_URL "http://localhost:3002/api/v1"
env_default SYSTEM_OIDC_KEY "$(pem_quoted "$KEYS_DIR/system-rp.pem")"
env_default SYSTEM_SERVICE_KEY "$(pem_quoted "$KEYS_DIR/system-service.pem")"
# POS（模擬店のレジ。SPEC-21）。services/pos（別のプロセス）が :3003 で待ち受け、pos-ui の Vite（:3010）が /api を中継する
env_default POS_PUBLIC_ORIGIN "$POS_DEV_ORIGIN"
env_default POS_ADDR ":3003"
env_default POS_OIDC_CLIENT_ID "pos"
env_default POS_OIDC_KEY "$(pem_quoted "$KEYS_DIR/pos-rp.pem")"
# Buddycom のパスワードの暗号鍵。ないと配布機能が無効になり、API がすべて 404 を返す
env_default BUDDYCOM_ENC_KEY "$(openssl rand -base64 32)"
env_default ENC_KEYS_TOTP "k1:$(openssl rand -base64 32)"
env_default ENC_KEYS_OIDC "k1:$(openssl rand -base64 32)"
env_default ENC_KEYS_SAML "k1:$(openssl rand -base64 32)"

# Run subsequent commands with .env.local values (e.g., ACCOUNTS_DATABASE_URL)
set -a
# shellcheck disable=SC1090
. "$ENV_FILE"
set +a

# --- 4. Kosensai ID DB --------------------------------------------------------
# Execute a single SQL statement via local psql or psql inside the compose postgres container
pg() {
  local db="$1" sql="$2" url
  url="$(printf '%s' "$PG_BASE" | sed -E 's#$#/'"$db"'#')"
  if command -v psql >/dev/null 2>&1; then
    psql -X -q -v ON_ERROR_STOP=1 -tA "$url" -c "$sql"
  else
    docker compose exec -T postgres psql -X -q -v ON_ERROR_STOP=1 -tA -U hr -d "$db" -c "$sql"
  fi
}

log "Connecting to Postgres (requires docker compose up -d)"
pg postgres "SELECT 1" >/dev/null 2>&1 || die "Cannot reach Postgres. Run docker compose up -d first."
if [ -z "$(pg postgres "SELECT 1 FROM pg_database WHERE datname = 'accounts'")" ]; then
  pg postgres "CREATE DATABASE accounts"
  log "Created database accounts"
fi

log "Migrating Kosensai ID DB"
(cd "$ROOT/services/accounts" && go run ./cmd/accounts migrate up)

# --- 5. KOS DB ------------------------------------------------------------------
log "Migrating KOS DB (pnpm db:migrate)"
pnpm db:migrate

if [ "$(pg hr "SELECT count(*) FROM users")" = "0" ]; then
  log "Seeding KOS dev data (pnpm db:seed)"
  pnpm db:seed
fi

# --- 6. Migrate KOS people into Kosensai ID -------------------------------------
log "Importing KOS people into Kosensai ID (import-legacy)"
(cd "$ROOT/services/accounts" && go run ./cmd/accounts import-legacy --system-database-url="$HR_DB_URL")

# --- 7. Dev admin --------------------------------------------------------------
if ! printf '%s' "$DEV_ADMIN_EMAIL" | grep -Eq '^[^@[:space:]'"'"']+@[^@[:space:]'"'"']+$'; then
  die "Invalid DEV_ADMIN_EMAIL format"
fi
if [ "$(pg hr "SELECT count(*) FROM person WHERE lower(email) = lower('$DEV_ADMIN_EMAIL')")" = "0" ]; then
  die "$DEV_ADMIN_EMAIL is not in KOS people (re-run after pnpm db:seed, or set DEV_ADMIN_EMAIL to a KOS person's email)"
fi
log "Dev admin: $DEV_ADMIN_EMAIL"
(cd "$ROOT/services/accounts" && go run ./cmd/accounts admin grant "$DEV_ADMIN_EMAIL")

# --- 8. OIDC clients (KOS RP and internal API) ----------------------------------
log "OIDC clients (hr-system, hr-service; keep if already present)"
(cd "$ROOT/services/accounts" && go run ./cmd/accounts oidc client add --if-missing \
  --id hr-system --name "KOS (dev)" \
  --redirect http://localhost:3000/api/v1/auth/callback \
  --post-logout http://localhost:3000/ \
  --backchannel http://localhost:3001/backchannel-logout \
  --jwks "$KEYS_DIR/system-rp.jwks.json" --first-party --scope openid)
# FedCM の許可オリジン（KOS の画面の origin。既存の登録にも足す。一覧は置き換え）
(cd "$ROOT/services/accounts" && go run ./cmd/accounts oidc client update \
  --id hr-system --fedcm-origin http://localhost:3000)
(cd "$ROOT/services/accounts" && go run ./cmd/accounts oidc client add --if-missing \
  --id hr-service --name "KOS Internal API (dev)" \
  --redirect http://localhost:3000/api/v1/auth/callback \
  --jwks "$KEYS_DIR/system-service.jwks.json" --service \
  --scope accounts:account.provision --scope accounts:buddycom.sync --scope accounts:buddycom.read)
# POS の RP（pos）。戻り先は Vite の origin（ブラウザが見る）。Back-Channel Logout は Kosensai ID からサーバー同士で送るので、POS の口に直接送る
(cd "$ROOT/services/accounts" && go run ./cmd/accounts oidc client add --if-missing \
  --id pos --name "POS (dev)" \
  --redirect "$POS_DEV_ORIGIN/api/v1/auth/callback" \
  --post-logout "$POS_DEV_ORIGIN/" \
  --backchannel "$POS_DEV_LISTEN/backchannel-logout" \
  --jwks "$KEYS_DIR/pos-rp.jwks.json" --first-party --scope openid --scope profile --scope email)
# POS の FedCM の許可オリジン（POS の画面の origin。既存の登録にも足す。一覧は置き換え）
(cd "$ROOT/services/accounts" && go run ./cmd/accounts oidc client update \
  --id pos --fedcm-origin "$POS_DEV_ORIGIN")

cat <<MSG

Setup complete. Start the services with:

    pnpm dev:go          # Start KOS (UI on :3000, API on :3001), Kosensai ID (:3002) and POS (UI on :3010, API on :3003) together

Open http://localhost:3000 in your browser and use "テストアカウントでログイン" with "$DEV_ADMIN_EMAIL".
Admins require a second factor (authenticator app or passkey); register one at /settings.
MSG