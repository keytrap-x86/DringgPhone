#include "api.hpp"
#include "presence_manager.hpp"
using namespace dringg;
extern "C" {
DG_API dg_status DG_CALL dg_presence_subscribe(dg_engine* engine, dg_account_id account,
                                               const char* destination, dg_presence_id* out_id) {
    if (out_id) *out_id = DG_INVALID_ID;
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        if (!out_id) return fail(DG_ERR_INVALID_ARG, "out_id is NULL");
        if (!eng.presence()) return fail(DG_ERR_INVALID_STATE, "presence manager is not running");
        return eng.presence()->subscribe(account, destination, *out_id);
    });
}
DG_API dg_status DG_CALL dg_presence_unsubscribe(dg_engine* engine, dg_presence_id subscription) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        if (!eng.presence()) return fail(DG_ERR_INVALID_STATE, "presence manager is not running");
        return eng.presence()->unsubscribe(subscription);
    });
}
}
