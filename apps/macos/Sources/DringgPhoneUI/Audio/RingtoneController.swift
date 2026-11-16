import AppKit
import DringgAppCore
import Foundation
import os

@MainActor
protocol RingtonePlayback: AnyObject {
    func start() -> Bool
    func stop()
}

/// One loop for all unanswered incoming calls, independent of notification permission and window focus.
@MainActor
final class RingtoneController {
    private let playback: any RingtonePlayback
    private var ringing = false
    private var stopped = false

    init(playback: any RingtonePlayback = SystemRingtonePlayback()) {
        self.playback = playback
    }

    func update(_ state: AppState) {
        guard !stopped else { return }
        let wanted = state.engine == .running && state.calls.values.contains {
            $0.state == .incoming && $0.direction == .incoming && !$0.userHandled
        }
        guard wanted != ringing else { return }
        ringing = wanted
        if wanted {
            _ = playback.start()
        } else {
            playback.stop()
        }
    }

    /// Shutdown can still deliver queued call events; none may start the sound again.
    func shutdown() {
        stopped = true
        if ringing { playback.stop() }
        ringing = false
    }
}

@MainActor
final class SystemRingtonePlayback: RingtonePlayback {
    private static let log = Logger(subsystem: AppIdentity.current.logSubsystem, category: "ringtone")
    private var sound: NSSound?

    static var resourceURL: URL? { Bundle.module.url(forResource: "ringtone", withExtension: "mp3") }

    func start() -> Bool {
        if sound == nil, let url = Self.resourceURL {
            sound = NSSound(contentsOf: url, byReference: true)
            sound?.loops = true
        }
        guard let sound else {
            Self.log.error("Bundled ringtone could not be loaded")
            return false
        }
        sound.currentTime = 0
        let started = sound.play()
        if !started { Self.log.error("Ringtone playback could not start") }
        return started
    }

    func stop() { _ = sound?.stop() }
}
