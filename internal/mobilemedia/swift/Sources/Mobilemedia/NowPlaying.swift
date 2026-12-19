import Foundation
import MediaPlayer

// The pure parts of the iOS media session: how a player Info becomes the
// system's Now Playing dictionary, which remote commands it offers, and
// what each remote command sends back to Go.

extension Duration {
    var seconds: Double {
        let c = components
        return Double(c.seconds) + Double(c.attoseconds) / 1_000_000_000_000_000_000
    }

    static func secondsClamped(_ seconds: Double) -> Duration {
        guard seconds.isFinite, seconds > 0 else { return .zero }
        return .milliseconds(Int64((seconds * 1000).rounded()))
    }
}

enum NowPlaying {
    static func rate(for state: State) -> Double {
        state == .playing ? 1 : 0
    }

    static func position(_ position: Duration, duration: Duration) -> Double {
        let p = max(position.seconds, 0)
        if duration.seconds > 0 {
            return min(p, duration.seconds)
        }
        return p
    }

    static func info(for info: Info, artwork: MPMediaItemArtwork?) -> [String: Any] {
        var dict: [String: Any] = [
            MPMediaItemPropertyTitle: info.track.title,
            MPMediaItemPropertyArtist: info.track.artist,
            MPMediaItemPropertyAlbumTitle: info.track.album,
            MPMediaItemPropertyPlaybackDuration: max(info.track.duration.seconds, 0),
            MPNowPlayingInfoPropertyElapsedPlaybackTime: position(info.position, duration: info.track.duration),
            MPNowPlayingInfoPropertyPlaybackRate: rate(for: info.state),
            MPNowPlayingInfoPropertyDefaultPlaybackRate: 1.0,
            MPNowPlayingInfoPropertyMediaType: MPNowPlayingInfoMediaType.audio.rawValue,
            MPNowPlayingInfoPropertyIsLiveStream: info.track.duration <= .zero,
        ]
        if let artwork {
            dict[MPMediaItemPropertyArtwork] = artwork
        }
        return dict
    }

    static func updatePlayback(_ dict: inout [String: Any], state: State, position: Duration, duration: Duration) {
        dict[MPNowPlayingInfoPropertyElapsedPlaybackTime] = NowPlaying.position(position, duration: duration)
        dict[MPNowPlayingInfoPropertyPlaybackRate] = rate(for: state)
        dict[MPNowPlayingInfoPropertyDefaultPlaybackRate] = 1.0
    }

    static func playbackState(for state: State) -> MPNowPlayingPlaybackState {
        switch state {
        case .playing: return .playing
        case .paused: return .paused
        case .stopped: return .stopped
        }
    }
}

/// The remote commands the current Info offers.
struct RemoteCommandAvailability: Equatable {
    var play = true
    var pause = true
    var togglePlayPause = true
    var stop = true
    var next: Bool
    var previous: Bool
    var seek: Bool
    var shuffle: Bool
    var shuffleOn: Bool

    init(info: Info) {
        next = info.canNext
        previous = info.canPrevious
        seek = info.canSeek && info.track.duration > .zero
        shuffle = info.canShuffle
        shuffleOn = info.shuffle
    }

    func apply(to center: MPRemoteCommandCenter) {
        center.playCommand.isEnabled = play
        center.pauseCommand.isEnabled = pause
        center.togglePlayPauseCommand.isEnabled = togglePlayPause
        center.stopCommand.isEnabled = stop
        center.nextTrackCommand.isEnabled = next
        center.previousTrackCommand.isEnabled = previous
        center.changePlaybackPositionCommand.isEnabled = seek
        center.changeShuffleModeCommand.isEnabled = shuffle
        center.changeShuffleModeCommand.currentShuffleType = shuffleOn ? .items : .off
        // Commands the app does not offer stay off so the system never
        // presents an unusable control.
        center.seekForwardCommand.isEnabled = false
        center.seekBackwardCommand.isEnabled = false
        center.skipForwardCommand.isEnabled = false
        center.skipBackwardCommand.isEnabled = false
        center.changePlaybackRateCommand.isEnabled = false
        center.changeRepeatModeCommand.isEnabled = false
        center.enableLanguageOptionCommand.isEnabled = false
        center.disableLanguageOptionCommand.isEnabled = false
        center.ratingCommand.isEnabled = false
        center.likeCommand.isEnabled = false
        center.dislikeCommand.isEnabled = false
        center.bookmarkCommand.isEnabled = false
    }

    static func disabled(on center: MPRemoteCommandCenter) {
        center.playCommand.isEnabled = false
        center.pauseCommand.isEnabled = false
        center.togglePlayPauseCommand.isEnabled = false
        center.stopCommand.isEnabled = false
        center.nextTrackCommand.isEnabled = false
        center.previousTrackCommand.isEnabled = false
        center.changePlaybackPositionCommand.isEnabled = false
        center.changeShuffleModeCommand.isEnabled = false
        center.changeShuffleModeCommand.currentShuffleType = .off
        center.seekForwardCommand.isEnabled = false
        center.seekBackwardCommand.isEnabled = false
        center.skipForwardCommand.isEnabled = false
        center.skipBackwardCommand.isEnabled = false
        center.changePlaybackRateCommand.isEnabled = false
        center.changeRepeatModeCommand.isEnabled = false
        center.enableLanguageOptionCommand.isEnabled = false
        center.disableLanguageOptionCommand.isEnabled = false
        center.ratingCommand.isEnabled = false
        center.likeCommand.isEnabled = false
        center.dislikeCommand.isEnabled = false
        center.bookmarkCommand.isEnabled = false
    }
}

/// The actions of MPRemoteCommandCenter, and what they send to Go.
enum RemoteAction {
    case play
    case pause
    case togglePlayPause
    case stop
    case next
    case previous
    case shuffle
    case seek

    func command(state: State, position: Duration = .zero) -> (Command, Duration) {
        switch self {
        case .play:
            return (.play, .zero)
        case .pause:
            return (.pause, .zero)
        case .togglePlayPause:
            return state == .playing ? (.pause, .zero) : (.play, .zero)
        case .stop:
            // The shared player has no stop command; Android's onStop also
            // pauses instead of clearing the current track.
            return (.pause, .zero)
        case .next:
            return (.next, .zero)
        case .previous:
            return (.previous, .zero)
        case .shuffle:
            return (.shuffle, .zero)
        case .seek:
            return (.seek, duration(position))
        }
    }

    private func duration(_ position: Duration) -> Duration {
        if position < .zero {
            return .zero
        }
        return position
    }
}
