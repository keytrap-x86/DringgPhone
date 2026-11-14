//! Baseline for the idle measurement: the core alone (null audio, no account,
//! no UI) for 12 s, so the spike's idle CPU/wake-ups can be split into core vs GPUI.
use dringg::{Engine, EngineConfig};
fn main() {
    let config = EngineConfig { null_audio: true, ..EngineConfig::default() };
    let engine = Engine::new(&config, |_| {}, None).expect("engine");
    std::thread::sleep(std::time::Duration::from_secs(12));
    engine.shutdown().expect("shutdown");
}
