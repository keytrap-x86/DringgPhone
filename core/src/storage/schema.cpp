#include "storage/schema.hpp"

namespace dringg::storage {

namespace {

// v1: saved account settings (NO secrets: no password column, ADR 0004) and call
// history. Timestamps are unix milliseconds. Text columns hold data exactly as
// the API received it (validated/sanitised before binding).
// application_id 0x44524E47 = "DRNG": Database::open refuses foreign databases.
constexpr const char kV1[] = R"sql(
PRAGMA application_id = 1146244679;

CREATE TABLE accounts (
  uuid           TEXT    NOT NULL PRIMARY KEY CHECK (length(uuid) = 36),
  display_name   TEXT    NOT NULL DEFAULT '',
  username       TEXT    NOT NULL,
  domain         TEXT    NOT NULL,
  auth_username  TEXT    NOT NULL DEFAULT '',
  outbound_proxy TEXT    NOT NULL DEFAULT '',
  transport      INTEGER NOT NULL CHECK (transport BETWEEN 0 AND 2),
  srtp           INTEGER NOT NULL CHECK (srtp BETWEEN 0 AND 2),
  srtp_allow_insecure_signaling INTEGER NOT NULL DEFAULT 0 CHECK (srtp_allow_insecure_signaling IN (0, 1)),
  reg_expiry_sec INTEGER NOT NULL DEFAULT 0 CHECK (reg_expiry_sec BETWEEN 0 AND 86400),
  enabled        INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  sort_order     INTEGER NOT NULL DEFAULT 0,
  created_at     INTEGER NOT NULL,
  updated_at     INTEGER NOT NULL
);
CREATE INDEX accounts_order ON accounts (sort_order, created_at);

CREATE TABLE call_history (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  account_uuid   TEXT,
  account_label  TEXT    NOT NULL DEFAULT '',
  direction      INTEGER NOT NULL CHECK (direction IN (0, 1)),
  remote_uri     TEXT    NOT NULL DEFAULT '',
  remote_display TEXT    NOT NULL DEFAULT '',
  started_at     INTEGER NOT NULL,
  answered_at    INTEGER,
  ended_at       INTEGER NOT NULL,
  duration_ms    INTEGER NOT NULL DEFAULT 0,
  end_sip_status INTEGER NOT NULL DEFAULT 0,
  end_reason     TEXT    NOT NULL DEFAULT '',
  answered       INTEGER NOT NULL DEFAULT 0 CHECK (answered IN (0, 1)),
  missed         INTEGER NOT NULL DEFAULT 0 CHECK (missed IN (0, 1)),
  srtp           INTEGER NOT NULL DEFAULT 0 CHECK (srtp IN (0, 1)),
  codec          TEXT    NOT NULL DEFAULT ''
);
)sql";

// v2: optional local call recording metadata per call_history row (WAV audio stays on disk).
constexpr const char kV2[] = R"sql(
ALTER TABLE call_history ADD COLUMN recording_path        TEXT    NOT NULL DEFAULT '';
ALTER TABLE call_history ADD COLUMN recording_duration_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE call_history ADD COLUMN recording_status      INTEGER NOT NULL DEFAULT 0;
)sql";

constexpr Migration kMigrations[] = {
    {1, kV1},
    {2, kV2},
};

} // namespace

std::span<const Migration> migrations() { return kMigrations; }

int latest_version() { return kMigrations[std::size(kMigrations) - 1].version; }

void migrate(Database& db, std::span<const Migration> list) {
    const int64_t current = db.user_version();
    bool pending = false;
    for (const Migration& m : list) pending = pending || m.version > current;
    if (!pending) return;
    Transaction tx(db);
    int previous = 0;
    for (const Migration& m : list) {
        if (m.version <= previous) throw Error("migration list is not strictly increasing");
        previous = m.version;
        if (m.version <= current) continue;
        db.exec(m.sql);
        // The pragma value is a constant of the migration list, never user input.
        const std::string stamp = "PRAGMA user_version = " + std::to_string(m.version);
        db.exec(stamp.c_str());
    }
    tx.commit();
}

std::unique_ptr<Database> open_and_migrate(const std::string& path) {
    std::unique_ptr<Database> db = Database::open(path, latest_version());
    migrate(*db, migrations());
    return db;
}

} // namespace dringg::storage
