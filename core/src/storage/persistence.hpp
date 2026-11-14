// Everything the engine keeps in SQLite, owned together (ADR 0004). Created and
// destroyed on the engine thread; only exists when dg_engine_config.db_path is set.
#pragma once

#include "call_history.hpp"
#include "saved_accounts.hpp"
#include "storage/database.hpp"

#include <memory>
#include <string>

namespace dringg {

class Persistence {
public:
    // Opens + migrates the database (throws storage::Error) and wires the recorder.
    Persistence(const std::string& db_path, CallHistoryRecorder::IdentityLookup identity,
                CallHistoryRecorder::ChangeNotifier history_changed);
    ~Persistence();

    storage::Database& database() { return *db_; }
    SavedAccounts& saved_accounts() { return saved_; }
    HistoryStore& history() { return history_; }
    CallHistoryRecorder& recorder() { return recorder_; }

private:
    storage::ProcessLock lock_;  // first: taken before the file is opened, released after it is closed
    std::unique_ptr<storage::Database> db_;
    SavedAccounts saved_;
    HistoryStore history_;
    CallHistoryRecorder recorder_;
};

} // namespace dringg
