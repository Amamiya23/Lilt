// Package mobilemedia publishes playback to the system's media controls:
// Android's media session and notification through the Kotlin module in
// kotlin/, and iOS's Now Playing info and remote commands through the
// Swift module in swift/.
package mobilemedia

import "time"

// Command is a transport command from the system's media controls.
type Command string

const (
	Play     Command = "play"
	Pause    Command = "pause"
	Next     Command = "next"
	Previous Command = "previous"
	Seek     Command = "seek"
	Shuffle  Command = "shuffle"
	Like     Command = "like"
)

// State is the playback state the system shows.
type State string

const (
	Playing State = "playing"
	Paused  State = "paused"
	Stopped State = "stopped"
)

// Track is what the system shows about the current track.
type Track struct {
	Title    string
	Artist   string
	Album    string
	Artwork  []byte
	Duration time.Duration
}

// Info is the complete state of the system media session.
type Info struct {
	Track       Track
	State       State
	Position    time.Duration
	CanNext     bool
	CanPrevious bool
	CanSeek     bool
	CanShuffle  bool
	Shuffle     bool
	CanLike     bool
	Liked       bool
}

// Session owns the system media session: Android's MediaSession, media
// notification and foreground service, or iOS's Now Playing information,
// remote commands and AVAudioSession.
//
//mygo:native
//mygo:mainthread
type Session interface {
	// Show replaces the current track and playback state.
	Show(info Info)
	// SetPlayback updates only the state and position of the current track.
	SetPlayback(state State, position time.Duration)
	// Clear removes the current track and its controls from the system.
	Clear()
	// OnCommand registers where media buttons and system controls send commands.
	OnCommand(fn func(cmd Command, position time.Duration))
}
