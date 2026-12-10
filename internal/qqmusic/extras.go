package qqmusic

import "time"

type Event struct {
	ID, Time int64
	User     User
	Pictures []struct{ SquareURL string }
	Info     struct{ LikedCount, CommentCount, ShareCount int }
	Content  EventContent
}
type EventContent struct {
	Msg       string
	Song      *Track
	Album     *AlbumProfile
	Artist    *ArtistProfile
	Playlist  *Playlist
	Video     bool
	Forwarded string
}
type Play struct {
	Track  Track
	At     time.Time
	Device string
}
type Comment struct {
	ID       int64
	RemoteID string
	User     struct {
		ID                  int64
		Nickname, AvatarURL string
	}
	Content    string
	Time       int64
	LikedCount int
	Liked      bool
	IPLocation struct{ Location string }
	BeReplied  []struct {
		User    struct{ Nickname string }
		Content string
	}
}
type Comments struct {
	Hot, Latest []Comment
	Total       int
	More        bool
}

const (
	FMDefault  = "DEFAULT"
	FMFamiliar = "FAMILIAR"
	FMExplore  = "EXPLORE"
)

// QQ does not expose these NetEase contracts. The QQ UI omits their entries.
func FMTrash(int64) error                                    { return ErrUnsupported }
func HeartMode(int64, int64, int64) ([]Track, error)         { return nil, ErrUnsupported }
func LikeComment(string, int64, bool) error                  { return ErrUnsupported }
func RecentPlays(int) ([]Play, error)                        { return nil, ErrUnsupported }
func FollowArtist(int64, bool) error                         { return ErrUnsupported }
func FollowedArtists() ([]ArtistProfile, error)              { return nil, ErrUnsupported }
func Events(int64, int, int64) ([]Event, int64, bool, error) { return nil, 0, false, ErrUnsupported }
