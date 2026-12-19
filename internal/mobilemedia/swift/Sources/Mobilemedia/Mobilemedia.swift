import AVFoundation
import Foundation
import MediaPlayer
import UIKit
import os

private let logger = Logger(subsystem: Bundle.main.bundleIdentifier ?? "dev.amamiya.qqmusic", category: "mobilemedia")

@MainActor
func makeSession() throws -> any Session {
    IOSSession()
}

/// Owns the iOS Now Playing info, remote command handlers and the
/// AVAudioSession used for background playback.
@MainActor
final class IOSSession: Session {
    private let center = MPRemoteCommandCenter.shared()
    private let nowPlaying = MPNowPlayingInfoCenter.default()
    private let audioSession = AVAudioSession.sharedInstance()

    private var info: Info?
    private var nowPlayingInfo: [String: Any] = [:]
    private var artwork: MPMediaItemArtwork?
    private var onCommand: (@Sendable (Command, Duration) -> Void)?
    private var handlerTokens: [Any] = []
    private var observerTokens: [NSObjectProtocol] = []
    private var resumeAfterInterruption = false

    init() {
        installCommandHandlers()
        RemoteCommandAvailability.disabled(on: center)
        observeAudioSession()
    }

    func show(info: Info) {
        self.info = info
        let image = makeArtwork(info.track.artwork)
        artwork = image
        nowPlayingInfo = NowPlaying.info(for: info, artwork: image)
        applyNowPlaying()
        RemoteCommandAvailability(info: info).apply(to: center)
        configureAudioSession(activate: info.state == .playing)
    }

    func setPlayback(state: State, position: Duration) {
        guard var current = info else { return }
        current.state = state
        current.position = position
        info = current
        if nowPlayingInfo.isEmpty {
            nowPlayingInfo = NowPlaying.info(for: current, artwork: artwork)
        } else {
            NowPlaying.updatePlayback(
                &nowPlayingInfo,
                state: state,
                position: position,
                duration: current.track.duration
            )
        }
        applyNowPlaying()
        configureAudioSession(activate: state == .playing)
    }

    func clear() {
        info = nil
        artwork = nil
        nowPlayingInfo = [:]
        resumeAfterInterruption = false
        nowPlaying.nowPlayingInfo = nil
        nowPlaying.playbackState = .stopped
        RemoteCommandAvailability.disabled(on: center)
        // Keep the audio session active: the player owns the AVAudioEngine
        // output, and deactivating the session here would stop audio that is
        // still playing or about to fade out.
    }

    func onCommand(fn: @escaping @Sendable (Command, Duration) -> Void) {
        onCommand = fn
    }

    private func applyNowPlaying() {
        nowPlaying.nowPlayingInfo = nowPlayingInfo
        if let info {
            nowPlaying.playbackState = NowPlaying.playbackState(for: info.state)
        }
    }

    private func makeArtwork(_ data: Data) -> MPMediaItemArtwork? {
        guard !data.isEmpty, let image = UIImage(data: data) else { return nil }
        return MPMediaItemArtwork(boundsSize: image.size) { _ in image }
    }

    private func configureAudioSession(activate: Bool) {
        do {
            if audioSession.category != .playback {
                try audioSession.setCategory(.playback, mode: .default, options: [])
            }
            if activate {
                try audioSession.setActive(true)
            }
        } catch {
            logger.error("audio session: \(error.localizedDescription, privacy: .public)")
        }
    }

    private func installCommandHandlers() {
        handlerTokens.append(center.playCommand.addTarget { [weak self] _ in
            Task { @MainActor [weak self] in _ = self?.handleRemoteAction(.play) }
            return .success
        })
        handlerTokens.append(center.pauseCommand.addTarget { [weak self] _ in
            Task { @MainActor [weak self] in _ = self?.handleRemoteAction(.pause) }
            return .success
        })
        handlerTokens.append(center.togglePlayPauseCommand.addTarget { [weak self] _ in
            Task { @MainActor [weak self] in _ = self?.handleRemoteAction(.togglePlayPause) }
            return .success
        })
        handlerTokens.append(center.stopCommand.addTarget { [weak self] _ in
            Task { @MainActor [weak self] in _ = self?.handleRemoteAction(.stop) }
            return .success
        })
        handlerTokens.append(center.nextTrackCommand.addTarget { [weak self] _ in
            Task { @MainActor [weak self] in _ = self?.handleRemoteAction(.next) }
            return .success
        })
        handlerTokens.append(center.previousTrackCommand.addTarget { [weak self] _ in
            Task { @MainActor [weak self] in _ = self?.handleRemoteAction(.previous) }
            return .success
        })
        handlerTokens.append(center.changePlaybackPositionCommand.addTarget { [weak self] event in
            guard let event = event as? MPChangePlaybackPositionCommandEvent else {
                return .commandFailed
            }
            let position = Duration.secondsClamped(event.positionTime)
            Task { @MainActor [weak self] in _ = self?.handleRemoteAction(.seek, position: position) }
            return .success
        })
        handlerTokens.append(center.changeShuffleModeCommand.addTarget { [weak self] event in
            let desired = (event as? MPChangeShuffleModeCommandEvent)?.shuffleType
            Task { @MainActor [weak self] in
                guard let self else { return }
                if let desired, let info = self.info {
                    let wantShuffle = desired != .off
                    if wantShuffle == info.shuffle { return }
                }
                _ = self.handleRemoteAction(.shuffle)
            }
            return .success
        })
    }

    @discardableResult
    func handleRemoteAction(_ action: RemoteAction, position: Duration = .zero) -> MPRemoteCommandHandlerStatus {
        guard let info, let send = onCommand else { return .noActionableNowPlayingItem }
        let (cmd, pos) = action.command(state: info.state, position: position)
        resumeAfterInterruption = false
        if cmd == .play {
            configureAudioSession(activate: true)
        }
        send(cmd, pos)
        return .success
    }

    private func observeAudioSession() {
        let nc = NotificationCenter.default
        observerTokens.append(nc.addObserver(
            forName: AVAudioSession.interruptionNotification,
            object: audioSession,
            queue: .main
        ) { [weak self] note in
            let type = (note.userInfo?[AVAudioSessionInterruptionTypeKey] as? NSNumber)?.uintValue
            let options = (note.userInfo?[AVAudioSessionInterruptionOptionKey] as? NSNumber)?.uintValue
            Task { @MainActor [weak self] in
                self?.audioSessionInterrupted(type: type, options: options)
            }
        })
        observerTokens.append(nc.addObserver(
            forName: AVAudioSession.routeChangeNotification,
            object: audioSession,
            queue: .main
        ) { [weak self] note in
            let reason = (note.userInfo?[AVAudioSessionRouteChangeReasonKey] as? NSNumber)?.uintValue
            Task { @MainActor [weak self] in
                self?.audioRouteChanged(reason: reason)
            }
        })
        observerTokens.append(nc.addObserver(
            forName: AVAudioSession.mediaServicesWereResetNotification,
            object: audioSession,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in
                guard let self else { return }
                self.configureAudioSession(activate: self.info?.state == .playing)
                self.applyNowPlaying()
            }
        })
    }

    private func audioSessionInterrupted(type: UInt?, options: UInt?) {
        guard let type, let kind = AVAudioSession.InterruptionType(rawValue: type) else { return }
        switch kind {
        case .began:
            guard let info, AudioPolicy.pausesOnInterruption(state: info.state), let send = onCommand else { return }
            resumeAfterInterruption = true
            send(.pause, .zero)
        case .ended:
            let shouldResume = AVAudioSession.InterruptionOptions(rawValue: options ?? 0).contains(.shouldResume)
            let resume = AudioPolicy.resumesAfterInterruption(
                wasPlaying: resumeAfterInterruption,
                shouldResume: shouldResume,
                state: info?.state ?? .stopped
            )
            resumeAfterInterruption = false
            guard resume, let send = onCommand else { return }
            configureAudioSession(activate: true)
            send(.play, .zero)
        @unknown default:
            break
        }
    }

    private func audioRouteChanged(reason: UInt?) {
        guard let reason, let kind = AVAudioSession.RouteChangeReason(rawValue: reason) else {
            configureAudioSession(activate: info?.state == .playing)
            return
        }
        switch kind {
        case .oldDeviceUnavailable:
            // Headphones or a Bluetooth headset went away: pause instead of
            // unexpectedly switching playback to the phone speaker.
            if AudioPolicy.pausesAfterRouteChange(reason: kind, state: info?.state ?? .stopped) {
                _ = handleRemoteAction(.pause)
            }
        default:
            configureAudioSession(activate: info?.state == .playing)
        }
    }
}
