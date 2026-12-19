import AVFoundation
import Foundation

/// How audio session interruptions and route changes affect the player.
enum AudioPolicy {
    static func pausesOnInterruption(state: State) -> Bool {
        state == .playing
    }

    static func resumesAfterInterruption(wasPlaying: Bool, shouldResume: Bool, state: State) -> Bool {
        wasPlaying && shouldResume && state != .playing
    }

    static func pausesAfterRouteChange(reason: AVAudioSession.RouteChangeReason, state: State) -> Bool {
        reason == .oldDeviceUnavailable && state == .playing
    }
}
