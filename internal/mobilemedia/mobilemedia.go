// Package mobilemedia publishes playback to Android's media session and
// notification controls through the Kotlin module in kotlin/.
package mobilemedia

import "time"

// Command is a transport command from Android's media controls.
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

// State is the playback state Android shows.
type State string

const (
	Playing State = "playing"
	Paused  State = "paused"
	Stopped State = "stopped"
)

// Track is what Android shows about the current track.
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

// Session owns Android's media session, notification and foreground service.
//
//mygo:native
//mygo:mainthread
type Session interface {
	// Show replaces the current track and playback state.
	Show(info Info)
	// SetPlayback updates only the state and position of the current track.
	SetPlayback(state State, position time.Duration)
	// Clear removes the media session, notification and foreground service.
	Clear()
	// OnCommand registers where media button and notification commands go.
	OnCommand(fn func(cmd Command, position time.Duration))
}
