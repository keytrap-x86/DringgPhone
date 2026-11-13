// Schema versioning (CORE-020): PRAGMA user_version plus an ordered migration
// list. Version N means "migrations 1..N have been applied". Only ever append
// to kMigrations; a shipped migration is never edited.
#pragma once

#include "storage/database.hpp"

#include <cstddef>
#include <memory>
#include <span>
#include <string>

namespace dringg::storage {

struct Migration {
    int version;       // strictly increasing, starting at 1
    const char* sql;   // constant DDL; no parameters
};

// The migrations of this build, in order. v1 creates everything.
std::span<const Migration> migrations();
int latest_version();  // version of the last migration

// Applies every migration above the database's user_version inside ONE
// transaction (all or nothing; user_version moves with them). A database that
// is already at or beyond the list's last version is left alone.
// Throws Error on a failing migration (nothing is changed then).
void migrate(Database& db, std::span<const Migration> list);

// Database::open(path) with this build's maximum version, then migrate().
std::unique_ptr<Database> open_and_migrate(const std::string& path);

} // namespace dringg::storage
