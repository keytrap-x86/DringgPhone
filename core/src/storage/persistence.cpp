#include "storage/persistence.hpp"

#include "storage/schema.hpp"

namespace dringg {

// Members are initialised in declaration order: db_ first, then the objects that reference it.
Persistence::Persistence(const std::string& db_path, CallHistoryRecorder::IdentityLookup identity,
                         CallHistoryRecorder::ChangeNotifier history_changed)
    : db_(storage::open_and_migrate(db_path)),
      saved_(*db_),
      history_(*db_),
      recorder_(history_, std::move(identity), std::move(history_changed)) {}

Persistence::~Persistence() = default;

} // namespace dringg
