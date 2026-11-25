package dgcore

import (
	"strings"
	"unsafe"
)

// buildEngineConfig fills dg_engine_config from cfg (callbacks are set by Create). keep holds the C
// strings the struct points to; the caller keeps it alive across the call (runtime.KeepAlive).
func buildEngineConfig(cfg Config) (cEngineConfig, []*byte, error) {
	const op = "dg_engine_create"
	var keep []*byte
	str := func(name, s string) (*byte, error) {
		p, err := optStr(op, name, s)
		keep = append(keep, p)
		return p, err
	}
	cc := cEngineConfig{
		StructSize: uint32(unsafe.Sizeof(cEngineConfig{})), ABIVersion: ABIVersion,
		LogLevel: int32(cfg.LogLevel), UDPPort: cfg.UDPPort, TCPPort: cfg.TCPPort, TLSPort: cfg.TLSPort,
		EnableTLS: b2i(cfg.EnableTLS), NullAudio: b2i(cfg.NullAudio), TLSInsecureSkipVerify: b2i(cfg.TLSInsecureSkipVerify),
		TLSTrustMode: int32(cfg.TLSTrustMode), AudioSessionMode: int32(cfg.AudioSessionMode),
	}
	var err error
	if cc.UserAgent, err = str("user_agent", cfg.UserAgent); err != nil {
		return cc, nil, err
	}
	if cc.TLSCAFile, err = str("tls_ca_file", cfg.TLSCAFile); err != nil {
		return cc, nil, err
	}
	if cc.StunServer, err = str("stun_server", cfg.StunServer); err != nil {
		return cc, nil, err
	}
	if cc.DNSServers, err = str("dns_servers", strings.Join(cfg.DNSServers, ",")); err != nil {
		return cc, nil, err
	}
	if cc.DBPath, err = str("db_path", cfg.DBPath); err != nil {
		return cc, nil, err
	}
	return cc, keep, nil
}
