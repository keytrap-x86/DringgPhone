#include "storage/persistence.hpp"

#include "storage/schema.hpp"

namespace dringg {

// Members are initialised in declaration order: the exclusive-use lock, db_, then the objects that
// reference it (destroyed in reverse: the lock is released after the database is closed).
Persistence::Persistence(const std::string& db_path, CallHistoryRecorder::IdentityLookup identity,
                         CallHistoryRecorder::ChangeNotifier history_changed)
    : lock_(db_path),
      db_(storage::open_and_migrate(db_path)),
      saved_(*db_),
      history_(*db_),
      recorder_(history_, std::move(identity), std::move(history_changed)) {}

Persistence::~Persistence() = default;

} // namespace dringg
