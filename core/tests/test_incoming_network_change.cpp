// Actual PJSIP TCP regression: a ringing incoming dialog must not outlive an explicit transport reset.
// Loopback, null audio and synthetic SIP only; no SIPp, external account or microphone is needed.
#include <doctest/doctest.h>

#include "test_support.hpp"
#include "call_manager.hpp"
#include "engine.hpp"

#include <pjsua2.hpp>

#include <cctype>
#include <chrono>
#include <map>
#include <optional>
#include <sstream>
#include <string>
#include <thread>

namespace {
using namespace std::chrono_literals;
using Clock = std::chrono::steady_clock;

struct Response {
    int status = 0;
    std::map<std::string, std::string> headers;
};

// One synthetic caller's TCP connection. Message contents never enter test diagnostics.
class IncomingTcpPeer {
public:
    IncomingTcpPeer(uint16_t engine_port, std::string identity) : target_port_(engine_port), identity_(std::move(identity)) {
        fd_ = ::socket(AF_INET, SOCK_STREAM, 0);
        REQUIRE(fd_ != dgtest::kInvalidSocket);
        sockaddr_in target{};
        target.sin_family = AF_INET;
        target.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
        target.sin_port = htons(engine_port);
        REQUIRE(::connect(fd_, reinterpret_cast<sockaddr*>(&target), sizeof(target)) == 0);
        sockaddr_in local{};
        dgtest::sock_len_t length = sizeof(local);
        REQUIRE(::getsockname(fd_, reinterpret_cast<sockaddr*>(&local), &length) == 0);
        local_port_ = ntohs(local.sin_port);
    }
    ~IncomingTcpPeer() { dgtest::close_socket(fd_); }

    void invite() {
        const std::string body = "v=0\r\no=fixture 1 1 IN IP4 127.0.0.1\r\ns=fixture\r\nc=IN IP4 127.0.0.1\r\n"
                                 "t=0 0\r\nm=audio 40000 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\na=sendrecv\r\n";
        send(request("INVITE", body));
    }

    void cancel() { send(request("CANCEL", "")); }

    void ack(const Response& response) {
        send(request("ACK", "", response.headers.at("to"), response.status / 100 == 2));
    }

    std::optional<Response> receive(std::chrono::milliseconds timeout) {
        const auto deadline = Clock::now() + timeout;
        while (buffer_.find("\r\n\r\n") == std::string::npos) {
            const auto left = std::chrono::duration_cast<std::chrono::milliseconds>(deadline - Clock::now());
            if (left <= 0ms || !dgtest::wait_readable(fd_, static_cast<int>(left.count()))) return std::nullopt;
            char bytes[8192];
            const long size = dgtest::recv_some(fd_, bytes, sizeof(bytes));
            if (size <= 0) return std::nullopt;
            buffer_.append(bytes, static_cast<size_t>(size));
            REQUIRE(buffer_.size() <= 32768);
        }
        const size_t end = buffer_.find("\r\n\r\n");
        const std::string header = buffer_.substr(0, end);
        std::istringstream lines(header);
        std::string line;
        REQUIRE(static_cast<bool>(std::getline(lines, line)));
        REQUIRE(line.rfind("SIP/2.0 ", 0) == 0);
        Response result;
        result.status = std::stoi(line.substr(8, 3));
        while (std::getline(lines, line)) {
            if (!line.empty() && line.back() == '\r') line.pop_back();
            const size_t colon = line.find(':');
            if (colon == std::string::npos) continue;
            std::string name = line.substr(0, colon);
            for (char& value : name) value = static_cast<char>(std::tolower(static_cast<unsigned char>(value)));
            size_t value = colon + 1;
            while (value < line.size() && line[value] == ' ') ++value;
            result.headers[name] = line.substr(value);
        }
        const size_t length = result.headers.contains("content-length") ? std::stoul(result.headers.at("content-length")) : 0;
        REQUIRE(length <= 16384);
        while (buffer_.size() < end + 4 + length) {
            const auto left = std::chrono::duration_cast<std::chrono::milliseconds>(deadline - Clock::now());
            if (left <= 0ms || !dgtest::wait_readable(fd_, static_cast<int>(left.count()))) return std::nullopt;
            char bytes[8192];
            const long size = dgtest::recv_some(fd_, bytes, sizeof(bytes));
            if (size <= 0) return std::nullopt;
            buffer_.append(bytes, static_cast<size_t>(size));
        }
        buffer_.erase(0, end + 4 + length);
        return result;
    }

    std::optional<Response> wait_status(int status, std::chrono::milliseconds timeout = 3s) {
        const auto deadline = Clock::now() + timeout;
        while (Clock::now() < deadline) {
            const auto response = receive(std::chrono::duration_cast<std::chrono::milliseconds>(deadline - Clock::now()));
            if (!response) return std::nullopt;
            if (response->status == status) return response;
        }
        return std::nullopt;
    }

private:
    std::string request(const std::string& method, const std::string& body, const std::string& to = "", bool ack_2xx = false) const {
        const std::string uri = "sip:fixture@127.0.0.1:" + std::to_string(target_port_);
        return method + " " + uri + " SIP/2.0\r\nVia: SIP/2.0/TCP 127.0.0.1:" + std::to_string(local_port_) +
               ";branch=z9hG4bK-" + identity_ + (ack_2xx ? "-ack" : "") + ";rport\r\nFrom: <sip:caller@127.0.0.1>;tag=" + identity_ +
               "\r\nTo: " + (to.empty() ? "<" + uri + ">" : to) + "\r\nCall-ID: " + identity_ +
               "@fixture.invalid\r\nCSeq: 1 " + method + "\r\nMax-Forwards: 70\r\nContact: <sip:caller@127.0.0.1:" +
               std::to_string(local_port_) + ";transport=tcp>\r\n" +
               (body.empty() ? "" : "Content-Type: application/sdp\r\n") + "Content-Length: " +
               std::to_string(body.size()) + "\r\n\r\n" + body;
    }

    void send(const std::string& message) {
        size_t sent = 0;
        while (sent < message.size()) {
            const auto count = ::send(fd_, message.data() + sent, static_cast<int>(message.size() - sent), 0);
            REQUIRE(count > 0);
            sent += static_cast<size_t>(count);
        }
    }

    dgtest::socket_t fd_ = dgtest::kInvalidSocket;
    uint16_t target_port_ = 0;
    uint16_t local_port_ = 0;
    std::string identity_;
    std::string buffer_;
};

struct IncomingNetworkEngine {
    dgtest::EventLog events;
    dg_engine* handle = nullptr;
    uint16_t port = 0;
    dg_account_id account = 0;

    IncomingNetworkEngine() {
        {
            dgtest::TcpListener reserved;
            REQUIRE(reserved.valid());
            port = reserved.port;
        }
        dg_engine_config config = dgtest::base_config(&dgtest::EventLog::callback, &events);
        config.tcp_port = port;
        config.db_path = ":memory:";
        REQUIRE(dg_engine_create(&config, &handle) == DG_OK);
        const std::string domain = "127.0.0.1:" + std::to_string(port);
        dg_account_config settings = dgtest::account_config("fixture", domain.c_str());
        settings.transport = DG_TRANSPORT_TCP;
        settings.register_on_add = 0;
        REQUIRE(dg_account_add(handle, &settings, &account) == DG_OK);
    }
    ~IncomingNetworkEngine() { if (handle) CHECK(dg_engine_destroy(handle) == DG_OK); }

    dg_call_id incoming(size_t from = 0) {
        dgtest::AnyEvent event;
        REQUIRE(events.wait_for([](const dgtest::AnyEvent& candidate) {
            return candidate.type == DG_EVENT_CALL_STATE && candidate.call_state == DG_CALL_INCOMING;
        }, &event, from, 3s));
        return event.call_id;
    }

    size_t ended_count(dg_call_id call) {
        size_t count = 0;
        for (const auto& event : events.for_call(call)) {
            if (event.type == DG_EVENT_CALL_STATE && event.call_state == DG_CALL_ENDED) ++count;
        }
        return count;
    }
};
} // namespace

TEST_CASE("network change: unanswered TCP incoming ends once before reset and a replacement leg cancels normally") {
    IncomingNetworkEngine engine;
    IncomingTcpPeer first(engine.port, "first-network-leg");
    first.invite();
    REQUIRE(first.wait_status(180));
    const dg_call_id first_id = engine.incoming();
    REQUIRE(dg_engine_handle_network_change(engine.handle) == DG_OK);
    dgtest::AnyEvent ended;
    const bool first_ended = engine.events.wait_call_state(first_id, DG_CALL_ENDED, &ended, 3s);
    CHECK(first_ended);
    if (first_ended) CHECK(ended.sip_status == 503);
    bool first_still_live = false;
    REQUIRE(engine.handle->impl.run_on_engine([&]() -> dg_status {
        first_still_live = engine.handle->impl.calls()->own_slot(first_id) != PJSUA_INVALID_ID;
        return DG_OK;
    }) == DG_OK);
    CHECK_FALSE(first_still_live);

    const size_t from = engine.events.size();
    IncomingTcpPeer second(engine.port, "replacement-network-leg");
    second.invite();
    REQUIRE(second.wait_status(180));
    const dg_call_id second_id = engine.incoming(from);
    REQUIRE(second_id != first_id);
    second.cancel();
    REQUIRE(second.wait_status(200));
    const auto cancelled = second.wait_status(487);
    REQUIRE(cancelled);
    second.ack(*cancelled);
    REQUIRE(engine.events.wait_call_state(second_id, DG_CALL_ENDED, &ended, 3s));
    CHECK(ended.sip_status == 487);
    CHECK(engine.ended_count(second_id) == 1);
    CHECK(engine.ended_count(first_id) == 1);
}

TEST_CASE("network change policy: answered incoming CONNECTING and ACTIVE dialogs are preserved") {
    IncomingNetworkEngine engine;
    IncomingTcpPeer caller(engine.port, "answered-preservation-leg");
    caller.invite();
    REQUIRE(caller.wait_status(180));
    const dg_call_id call = engine.incoming();
    REQUIRE(dg_call_answer(engine.handle, call) == DG_OK);
    const auto accepted = caller.wait_status(200);
    REQUIRE(accepted);
    REQUIRE(engine.events.wait_call_state(call, DG_CALL_CONNECTING, nullptr, 3s));
    REQUIRE(engine.handle->impl.run_on_engine([&]() -> dg_status {
        engine.handle->impl.calls()->end_unanswered_incoming_for_network_change();
        return DG_OK;
    }) == DG_OK);
    CHECK_FALSE(engine.events.wait_call_state(call, DG_CALL_ENDED, nullptr, 200ms));
    caller.ack(*accepted);
    REQUIRE(engine.events.wait_call_state(call, DG_CALL_ACTIVE, nullptr, 3s));
    REQUIRE(engine.handle->impl.run_on_engine([&]() -> dg_status {
        engine.handle->impl.calls()->end_unanswered_incoming_for_network_change();
        return DG_OK;
    }) == DG_OK);
    CHECK_FALSE(engine.events.wait_call_state(call, DG_CALL_ENDED, nullptr, 200ms));
    REQUIRE(dg_call_hangup(engine.handle, call, 0) == DG_OK);
    REQUIRE(engine.events.wait_call_state(call, DG_CALL_ENDED, nullptr, 3s));
    CHECK(engine.ended_count(call) == 1);
}
