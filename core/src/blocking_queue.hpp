// Mutex + condition-variable MPSC FIFO with a "closed" state.
// Used for exactly two queues (threading-model.md rule 6): commands and events.
#pragma once

#include <condition_variable>
#include <deque>
#include <mutex>
#include <optional>
#include <utility>

namespace dringg {

template <class T>
class BlockingQueue {
public:
    // Returns false (and drops nothing into the queue) once closed.
    bool push(T item) {
        {
            std::lock_guard<std::mutex> lock(mutex_);
            if (closed_) return false;
            items_.push_back(std::move(item));
        }
        cv_.notify_one();
        return true;
    }

    // Appends a final item and closes atomically, so nothing can be queued
    // after it. Returns false if the queue was already closed.
    bool close_and_push(T item) {
        {
            std::lock_guard<std::mutex> lock(mutex_);
            if (closed_) return false;
            items_.push_back(std::move(item));
            closed_ = true;
        }
        cv_.notify_all();
        return true;
    }

    void close() {
        {
            std::lock_guard<std::mutex> lock(mutex_);
            closed_ = true;
        }
        cv_.notify_all();
    }

    // Blocks until an item is available; returns nullopt once closed and empty.
    std::optional<T> pop_wait() {
        std::unique_lock<std::mutex> lock(mutex_);
        cv_.wait(lock, [this] { return closed_ || !items_.empty(); });
        if (items_.empty()) return std::nullopt;
        T item = std::move(items_.front());
        items_.pop_front();
        return item;
    }

    // Non-blocking: takes everything queued so far.
    std::deque<T> take_all() {
        std::lock_guard<std::mutex> lock(mutex_);
        return std::exchange(items_, {});
    }

    // Closes and takes everything still queued.
    std::deque<T> close_and_take_all() {
        std::deque<T> out;
        {
            std::lock_guard<std::mutex> lock(mutex_);
            closed_ = true;
            out = std::exchange(items_, {});
        }
        cv_.notify_all();
        return out;
    }

private:
    std::mutex mutex_;
    std::condition_variable cv_;
    std::deque<T> items_;
    bool closed_ = false;
};

} // namespace dringg
