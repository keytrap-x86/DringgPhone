package dgcore

import (
	"testing"
	"unsafe"
)

// The numbers below are copied from core/tests/test_abi_layout.cpp (DG_FIELD / DG_SIZE,
// 64-bit baseline). A header change that moves a field fails the C++ test first; this test
// then fails until the Go mirror in abi.go is updated.

type field struct {
	name string
	got  uintptr
	want uintptr
}

func check(t *testing.T, sname string, gotSize, wantSize uintptr, fs []field) {
	t.Helper()
	if gotSize != wantSize {
		t.Errorf("sizeof(%s) = %d, want %d", sname, gotSize, wantSize)
	}
	for _, f := range fs {
		if f.got != f.want {
			t.Errorf("offsetof(%s.%s) = %d, want %d", sname, f.name, f.got, f.want)
		}
	}
}

func TestPointerSize(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Fatal("the mirrors are the 64-bit layout")
	}
}

func TestEventLayout(t *testing.T) {
	var s cEvent
	check(t, "dg_event", unsafe.Sizeof(s), 112, []field{
		{"struct_size", unsafe.Offsetof(s.StructSize), 0}, {"type", unsafe.Offsetof(s.Type), 4},
		{"account_id", unsafe.Offsetof(s.AccountID), 8}, {"call_id", unsafe.Offsetof(s.CallID), 12},
		{"reg_state", unsafe.Offsetof(s.RegState), 16}, {"call_state", unsafe.Offsetof(s.CallState), 20},
		{"direction", unsafe.Offsetof(s.Direction), 24}, {"media_state", unsafe.Offsetof(s.MediaState), 28},
		{"sip_status", unsafe.Offsetof(s.SIPStatus), 32}, {"srtp_active", unsafe.Offsetof(s.SRTPActive), 36},
		{"dtmf_digit", unsafe.Offsetof(s.DTMFDigit), 40}, {"remote_uri", unsafe.Offsetof(s.RemoteURI), 48},
		{"reason", unsafe.Offsetof(s.Reason), 56}, {"codec", unsafe.Offsetof(s.Codec), 64},
		{"transfer_state", unsafe.Offsetof(s.TransferState), 72}, {"audio_state", unsafe.Offsetof(s.AudioState), 76},
		{"push_token", unsafe.Offsetof(s.PushToken), 80}, {"presence_id", unsafe.Offsetof(s.PresenceID), 88},
		{"presence_state", unsafe.Offsetof(s.PresenceState), 92},
		{"recording_state", unsafe.Offsetof(s.RecordingState), 96},
		{"recording_duration_ms", unsafe.Offsetof(s.RecordingDurationMs), 100},
		{"recording_path", unsafe.Offsetof(s.RecordingPath), 104},
	})
}

func TestEngineConfigLayout(t *testing.T) {
	var s cEngineConfig
	check(t, "dg_engine_config", unsafe.Sizeof(s), 120, []field{
		{"struct_size", unsafe.Offsetof(s.StructSize), 0}, {"abi_version", unsafe.Offsetof(s.ABIVersion), 4},
		{"user_agent", unsafe.Offsetof(s.UserAgent), 8}, {"on_event", unsafe.Offsetof(s.OnEvent), 16},
		{"event_user_data", unsafe.Offsetof(s.EventUserData), 24}, {"on_log", unsafe.Offsetof(s.OnLog), 32},
		{"log_user_data", unsafe.Offsetof(s.LogUserData), 40}, {"log_level", unsafe.Offsetof(s.LogLevel), 48},
		{"udp_port", unsafe.Offsetof(s.UDPPort), 52}, {"tcp_port", unsafe.Offsetof(s.TCPPort), 54},
		{"tls_port", unsafe.Offsetof(s.TLSPort), 56}, {"enable_tls", unsafe.Offsetof(s.EnableTLS), 60},
		{"tls_ca_file", unsafe.Offsetof(s.TLSCAFile), 64}, {"stun_server", unsafe.Offsetof(s.StunServer), 72},
		{"null_audio", unsafe.Offsetof(s.NullAudio), 80},
		{"tls_insecure_skip_verify", unsafe.Offsetof(s.TLSInsecureSkipVerify), 84},
		{"tls_trust_mode", unsafe.Offsetof(s.TLSTrustMode), 88}, {"dns_servers", unsafe.Offsetof(s.DNSServers), 96},
		{"db_path", unsafe.Offsetof(s.DBPath), 104}, {"audio_session_mode", unsafe.Offsetof(s.AudioSessionMode), 112},
		{"reserved0", unsafe.Offsetof(s.Reserved0), 116},
	})
}

func TestAccountConfigLayout(t *testing.T) {
	var s cAccountConfig
	check(t, "dg_account_config", unsafe.Sizeof(s), 112, []field{
		{"struct_size", unsafe.Offsetof(s.StructSize), 0}, {"display_name", unsafe.Offsetof(s.DisplayName), 8},
		{"username", unsafe.Offsetof(s.Username), 16}, {"domain", unsafe.Offsetof(s.Domain), 24},
		{"auth_username", unsafe.Offsetof(s.AuthUsername), 32}, {"password", unsafe.Offsetof(s.Password), 40},
		{"outbound_proxy", unsafe.Offsetof(s.OutboundProxy), 48}, {"transport", unsafe.Offsetof(s.Transport), 56},
		{"srtp", unsafe.Offsetof(s.SRTP), 60}, {"reg_expiry_sec", unsafe.Offsetof(s.RegExpirySec), 64},
		{"register_on_add", unsafe.Offsetof(s.RegisterOnAdd), 68},
		{"srtp_allow_insecure_signaling", unsafe.Offsetof(s.SRTPAllowInsecureSignaling), 72},
		{"uuid", unsafe.Offsetof(s.UUID), 80}, {"push_provider", unsafe.Offsetof(s.PushProvider), 88},
		{"push_param", unsafe.Offsetof(s.PushParam), 96}, {"push_prid", unsafe.Offsetof(s.PushPrid), 104},
	})
}

func TestCallStatsLayout(t *testing.T) {
	var s cCallStats
	check(t, "dg_call_stats", unsafe.Sizeof(s), 40, []field{
		{"struct_size", unsafe.Offsetof(s.StructSize), 0}, {"duration_ms", unsafe.Offsetof(s.DurationMs), 4},
		{"rx_packets", unsafe.Offsetof(s.RxPackets), 8}, {"tx_packets", unsafe.Offsetof(s.TxPackets), 16},
		{"rx_lost", unsafe.Offsetof(s.RxLost), 24}, {"rx_jitter_usec", unsafe.Offsetof(s.RxJitterUsec), 32},
		{"rtt_usec", unsafe.Offsetof(s.RttUsec), 36},
	})
}

func TestAudioDeviceLayout(t *testing.T) {
	var s cAudioDevice
	check(t, "dg_audio_device", unsafe.Sizeof(s), 184, []field{
		{"struct_size", unsafe.Offsetof(s.StructSize), 0}, {"id", unsafe.Offsetof(s.ID), 4},
		{"input_channels", unsafe.Offsetof(s.InputChannels), 8}, {"output_channels", unsafe.Offsetof(s.OutputChannels), 12},
		{"is_default_input", unsafe.Offsetof(s.IsDefaultInput), 16}, {"is_default_output", unsafe.Offsetof(s.IsDefaultOutput), 20},
		{"name", unsafe.Offsetof(s.Name), 24}, {"driver", unsafe.Offsetof(s.Driver), 152},
	})
}

func TestSavedAccountLayout(t *testing.T) {
	var s cSavedAccount
	check(t, "dg_saved_account", unsafe.Sizeof(s), 984, []field{
		{"struct_size", unsafe.Offsetof(s.StructSize), 0}, {"transport", unsafe.Offsetof(s.Transport), 4},
		{"srtp", unsafe.Offsetof(s.SRTP), 8}, {"srtp_allow_insecure_signaling", unsafe.Offsetof(s.SRTPAllowInsecureSignaling), 12},
		{"reg_expiry_sec", unsafe.Offsetof(s.RegExpirySec), 16}, {"enabled", unsafe.Offsetof(s.Enabled), 20},
		{"sort_order", unsafe.Offsetof(s.SortOrder), 24}, {"reserved0", unsafe.Offsetof(s.Reserved0), 28},
		{"created_at", unsafe.Offsetof(s.CreatedAt), 32}, {"updated_at", unsafe.Offsetof(s.UpdatedAt), 40},
		{"uuid", unsafe.Offsetof(s.UUID), 48}, {"display_name", unsafe.Offsetof(s.DisplayName), 88},
		{"username", unsafe.Offsetof(s.Username), 216}, {"domain", unsafe.Offsetof(s.Domain), 344},
		{"auth_username", unsafe.Offsetof(s.AuthUsername), 600}, {"outbound_proxy", unsafe.Offsetof(s.OutboundProxy), 728},
	})
}

func TestHistoryEntryLayout(t *testing.T) {
	var s cHistoryEntry
	check(t, "dg_history_entry", unsafe.Sizeof(s), 1432, []field{
		{"struct_size", unsafe.Offsetof(s.StructSize), 0}, {"direction", unsafe.Offsetof(s.Direction), 4},
		{"answered", unsafe.Offsetof(s.Answered), 8}, {"missed", unsafe.Offsetof(s.Missed), 12},
		{"srtp", unsafe.Offsetof(s.SRTP), 16}, {"end_sip_status", unsafe.Offsetof(s.EndSIPStatus), 20},
		{"id", unsafe.Offsetof(s.ID), 24}, {"started_at", unsafe.Offsetof(s.StartedAt), 32},
		{"answered_at", unsafe.Offsetof(s.AnsweredAt), 40}, {"ended_at", unsafe.Offsetof(s.EndedAt), 48},
		{"duration_ms", unsafe.Offsetof(s.DurationMs), 56}, {"remote_uri", unsafe.Offsetof(s.RemoteURI), 64},
		{"remote_display", unsafe.Offsetof(s.RemoteDisplay), 320}, {"account_uuid", unsafe.Offsetof(s.AccountUUID), 448},
		{"account_label", unsafe.Offsetof(s.AccountLabel), 488}, {"end_reason", unsafe.Offsetof(s.EndReason), 744},
		{"codec", unsafe.Offsetof(s.Codec), 872}, {"recording_status", unsafe.Offsetof(s.RecordingStatus), 904},
		{"reserved0", unsafe.Offsetof(s.Reserved0), 908}, {"recording_duration_ms", unsafe.Offsetof(s.RecordingDurationMs), 912},
		{"recording_path", unsafe.Offsetof(s.RecordingPath), 920},
	})
}
