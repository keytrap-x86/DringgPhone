// Wakes the engine thread out of libHandleEvents() when a command is posted
// (ADR 0003: "commands wake the loop"). A loopback UDP socket is registered
// with PJSIP's ioqueue; wake() sends one byte to it from any thread.
// If it cannot be set up the engine still works, bounded by the poll slice.
#pragma once

#include <memory>

namespace dringg {

class PollWaker {
public:
    PollWaker();
    ~PollWaker();
    PollWaker(const PollWaker&) = delete;
    PollWaker& operator=(const PollWaker&) = delete;

    // Engine thread, after libInit. Returns false (and logs) on failure.
    bool open();
    // Engine thread, before libDestroy. Idempotent.
    void close();
    // Any thread. No-op when not open.
    void wake();
    // Engine thread, before draining the command queue.
    void clear_pending();

private:
    struct State;
    std::unique_ptr<State> state_;
};

} // namespace dringg
