// Account C ABI: add, remove, set_registered. The model lives in account_manager.cpp.
#include "account_manager.hpp"
#include "api.hpp"
#include "call_manager.hpp"

using namespace dringg;

extern "C" {

DG_API dg_status DG_CALL dg_account_add(dg_engine* engine, const dg_account_config* config,
                                        dg_account_id* out_id) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        if (!out_id) return fail(DG_ERR_INVALID_ARG, "out_id is NULL");
        *out_id = DG_INVALID_ID;
        if (!config) return fail(DG_ERR_INVALID_ARG, "config is NULL");
        const dg_account_config c = read_sized(config);  // strings stay borrowed for this call
        return eng.accounts().add(c, *out_id);
    });
}

DG_API dg_status DG_CALL dg_account_remove(dg_engine* engine, dg_account_id id) {
    return engine_call(engine, [&](Engine& eng) -> dg_status { return eng.accounts().remove(id); });
}

DG_API dg_status DG_CALL dg_account_remove_if_idle(dg_engine* engine, dg_account_id id) {
    return engine_call(engine, [&](Engine& eng) -> dg_status {
        auto* calls = eng.calls();
        if (!calls) return fail(DG_ERR_INVALID_STATE, "call manager is not running");
        if (calls->has_calls(id)) return fail(DG_ERR_INVALID_STATE, "account has live calls");
        return eng.accounts().remove(id);
    });
}

DG_API dg_status DG_CALL dg_account_set_registered(dg_engine* engine, dg_account_id id, int32_t registered) {
    return engine_call(engine,
                       [&](Engine& eng) -> dg_status { return eng.accounts().set_registered(id, registered != 0); });
}

} // extern "C"
