import AVFoundation
import MediaPlayer
import XCTest
@testable import Mobilemedia

final class CommandSink: @unchecked Sendable {
    private let lock = NSLock()
    private var items: [(Command, Duration)] = []

    func add(_ command: Command, _ position: Duration) {
        lock.lock()
        items.append((command, position))
        lock.unlock()
    }

    var received: [(Command, Duration)] {
        lock.lock()
        defer { lock.unlock() }
        return items
    }
}

final class MobilemediaTests: XCTestCase {
    private let track = Track(
        title: "Song",
        artist: "Artist",
        album: "Album",
        artwork: Data(),
        duration: .seconds(180)
    )

    private func makeInfo(
        state: State = .playing,
        position: Duration = .seconds(10),
        canNext: Bool = true,
        canPrevious: Bool = true,
        canSeek: Bool = true,
        canShuffle: Bool = true,
        shuffle: Bool = false
    ) -> Info {
        Info(
            track: track,
            state: state,
            position: position,
            canNext: canNext,
            canPrevious: canPrevious,
            canSeek: canSeek,
            canShuffle: canShuffle,
            shuffle: shuffle,
            canLike: false,
            liked: false
        )
    }

    // Now Playing carries track metadata, duration and playback state at the right rate.
    func testNowPlayingInfoMapsTrackAndPlayback() {
        let info = makeInfo(state: .playing, position: .seconds(10))
        var dict = NowPlaying.info(for: info, artwork: nil)
        XCTAssertEqual(dict[MPMediaItemPropertyTitle] as? String, "Song")
        XCTAssertEqual(dict[MPMediaItemPropertyArtist] as? String, "Artist")
        XCTAssertEqual(dict[MPMediaItemPropertyAlbumTitle] as? String, "Album")
        XCTAssertEqual(dict[MPMediaItemPropertyPlaybackDuration] as? Double, 180)
        XCTAssertEqual(dict[MPNowPlayingInfoPropertyElapsedPlaybackTime] as? Double, 10)
        XCTAssertEqual(dict[MPNowPlayingInfoPropertyPlaybackRate] as? Double, 1)
        XCTAssertEqual(dict[MPNowPlayingInfoPropertyDefaultPlaybackRate] as? Double, 1)
        XCTAssertEqual(NowPlaying.playbackState(for: .playing), .playing)

        NowPlaying.updatePlayback(&dict, state: .paused, position: .seconds(42), duration: .seconds(180))
        XCTAssertEqual(dict[MPNowPlayingInfoPropertyElapsedPlaybackTime] as? Double, 42)
        XCTAssertEqual(dict[MPNowPlayingInfoPropertyPlaybackRate] as? Double, 0)
        XCTAssertEqual(NowPlaying.playbackState(for: .paused), .paused)
        XCTAssertEqual(NowPlaying.playbackState(for: .stopped), .stopped)
    }

    // Clamping keeps elapsed time within the current track.
    func testNowPlayingInfoClampsPosition() {
        let dict = NowPlaying.info(for: makeInfo(position: .seconds(500)), artwork: nil)
        XCTAssertEqual(dict[MPNowPlayingInfoPropertyElapsedPlaybackTime] as? Double, 180)
    }

    // Transport capabilities follow the player's Info flags rather than always being enabled.
    func testRemoteCommandAvailabilityFollowsInfo() {
        let center = MPRemoteCommandCenter.shared()
        var availability = RemoteCommandAvailability(info: makeInfo(canNext: false, canPrevious: false, canSeek: false, canShuffle: false, shuffle: false))
        XCTAssertFalse(availability.next)
        XCTAssertFalse(availability.previous)
        XCTAssertFalse(availability.seek)
        XCTAssertFalse(availability.shuffle)
        availability.apply(to: center)
        XCTAssertFalse(center.nextTrackCommand.isEnabled)
        XCTAssertFalse(center.previousTrackCommand.isEnabled)
        XCTAssertFalse(center.changePlaybackPositionCommand.isEnabled)
        XCTAssertFalse(center.changeShuffleModeCommand.isEnabled)
        XCTAssertEqual(center.changeShuffleModeCommand.currentShuffleType, .off)
        XCTAssertFalse(center.likeCommand.isEnabled)

        availability = RemoteCommandAvailability(info: makeInfo(canNext: true, canPrevious: true, canSeek: true, canShuffle: true, shuffle: true))
        availability.apply(to: center)
        XCTAssertTrue(center.nextTrackCommand.isEnabled)
        XCTAssertTrue(center.previousTrackCommand.isEnabled)
        XCTAssertTrue(center.changePlaybackPositionCommand.isEnabled)
        XCTAssertTrue(center.changeShuffleModeCommand.isEnabled)
        XCTAssertEqual(center.changeShuffleModeCommand.currentShuffleType, .items)

        RemoteCommandAvailability.disabled(on: center)
        XCTAssertFalse(center.playCommand.isEnabled)
        XCTAssertFalse(center.togglePlayPauseCommand.isEnabled)
        XCTAssertFalse(center.stopCommand.isEnabled)
    }

    // Seek needs both CanSeek and a known duration.
    func testSeekDisabledWithoutDuration() {
        let zero = Track(title: "Live", artist: "", album: "", artwork: Data(), duration: .zero)
        let info = Info(
            track: zero,
            state: .playing,
            position: .zero,
            canNext: false,
            canPrevious: false,
            canSeek: true,
            canShuffle: false,
            shuffle: false,
            canLike: false,
            liked: false
        )
        XCTAssertFalse(RemoteCommandAvailability(info: info).seek)
    }

    // Interruptions pause only playing audio, resume only when the system asks, and old outputs pause playback.
    func testAudioInterruptionAndRoutePolicy() {
        XCTAssertTrue(AudioPolicy.pausesOnInterruption(state: .playing))
        XCTAssertFalse(AudioPolicy.pausesOnInterruption(state: .paused))
        XCTAssertTrue(AudioPolicy.resumesAfterInterruption(wasPlaying: true, shouldResume: true, state: .paused))
        XCTAssertFalse(AudioPolicy.resumesAfterInterruption(wasPlaying: true, shouldResume: false, state: .paused))
        XCTAssertFalse(AudioPolicy.resumesAfterInterruption(wasPlaying: false, shouldResume: true, state: .paused))
        XCTAssertTrue(AudioPolicy.pausesAfterRouteChange(reason: .oldDeviceUnavailable, state: .playing))
        XCTAssertFalse(AudioPolicy.pausesAfterRouteChange(reason: .newDeviceAvailable, state: .playing))
        XCTAssertFalse(AudioPolicy.pausesAfterRouteChange(reason: .oldDeviceUnavailable, state: .paused))
    }

    // The iOS session publishes to the system Now Playing center and keeps its commands in sync.
    @MainActor
    func testSessionPublishesNowPlayingAndDispatchesCommands() throws {
        guard let session = try makeSession() as? IOSSession else {
            return XCTFail("makeSession did not make IOSSession")
        }
        let sink = CommandSink()
        session.onCommand { sink.add($0, $1) }
        session.show(info: makeInfo(state: .playing, position: .seconds(10)))
        let center = MPNowPlayingInfoCenter.default()
        XCTAssertEqual(center.nowPlayingInfo?[MPMediaItemPropertyTitle] as? String, "Song")
        XCTAssertEqual(center.nowPlayingInfo?[MPNowPlayingInfoPropertyPlaybackRate] as? Double, 1)
        XCTAssertTrue(MPRemoteCommandCenter.shared().nextTrackCommand.isEnabled)

        _ = session.handleRemoteAction(.togglePlayPause)
        _ = session.handleRemoteAction(.next)
        _ = session.handleRemoteAction(.seek, position: .seconds(35))
        _ = session.handleRemoteAction(.shuffle)
        XCTAssertEqual(sink.received.map(\.0), [.pause, .next, .seek, .shuffle])
        XCTAssertEqual(sink.received[2].1, .seconds(35))

        session.setPlayback(state: .paused, position: .seconds(30))
        XCTAssertEqual(center.nowPlayingInfo?[MPNowPlayingInfoPropertyPlaybackRate] as? Double, 0)
        XCTAssertEqual(center.nowPlayingInfo?[MPNowPlayingInfoPropertyElapsedPlaybackTime] as? Double, 30)
        _ = session.handleRemoteAction(.togglePlayPause)
        XCTAssertEqual(sink.received.last?.0, .play)

        session.clear()
        XCTAssertNil(center.nowPlayingInfo)
        XCTAssertFalse(MPRemoteCommandCenter.shared().playCommand.isEnabled)
        XCTAssertEqual(AVAudioSession.sharedInstance().category, .playback)
        _ = session.handleRemoteAction(.play)
        XCTAssertEqual(sink.received.count, 5)
    }

    // Remote commands map to the shared Command enum, including toggle and stop fallbacks.
    func testRemoteCommandsDispatchToGo() {
        XCTAssertEqual(RemoteAction.play.command(state: .playing).0, .play)
        XCTAssertEqual(RemoteAction.pause.command(state: .playing).0, .pause)
        XCTAssertEqual(RemoteAction.togglePlayPause.command(state: .playing).0, .pause)
        XCTAssertEqual(RemoteAction.togglePlayPause.command(state: .paused).0, .play)
        XCTAssertEqual(RemoteAction.stop.command(state: .playing).0, .pause)
        XCTAssertEqual(RemoteAction.next.command(state: .playing).0, .next)
        XCTAssertEqual(RemoteAction.previous.command(state: .playing).0, .previous)
        XCTAssertEqual(RemoteAction.shuffle.command(state: .playing).0, .shuffle)
        XCTAssertEqual(RemoteAction.seek.command(state: .playing, position: .seconds(35)).0, .seek)
        XCTAssertEqual(RemoteAction.seek.command(state: .playing, position: .seconds(35)).1, .seconds(35))
        XCTAssertEqual(RemoteAction.seek.command(state: .playing, position: .seconds(-1)).1, .zero)
    }
}
