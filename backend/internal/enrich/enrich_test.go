package enrich

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/zmb3/spotify/v2"
)

func TestVote(t *testing.T) {
	cases := []struct {
		name  string
		lists [][]string
		want  []string
	}{
		{"none", nil, nil},
		{"single voter wins", [][]string{{"shoegaze"}}, []string{"shoegaze"}},
		{"outlier dropped with three voters", [][]string{{"shoegaze", "dream pop"}, {"shoegaze"}, {"techno"}}, []string{"shoegaze"}},
		{"duplicates count once per artist", [][]string{{"jazz", "jazz"}, {"soul"}, {"blues"}}, nil},
		{"capped at three, most votes first", [][]string{{"a", "b", "c", "d"}, {"a", "b", "c", "d"}, {"d"}}, []string{"d", "a", "b"}},
	}
	for _, c := range cases {
		if got := Vote(c.lists); !slices.Equal(got, c.want) {
			t.Errorf("%s: Vote = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestIsGenreTag(t *testing.T) {
	vocab := map[string]bool{"shoegaze": true}
	for tag, want := range map[string]bool{
		"shoegaze": true, "Indie Rock": true, "french hip hop": true,
		"seen live": false, "80s": false, "female vocalists": false, "": false,
	} {
		if got := IsGenreTag(tag, vocab); got != want {
			t.Errorf("IsGenreTag(%q) = %v, want %v", tag, got, want)
		}
	}
}

func TestNameKey(t *testing.T) {
	if NameKey("Beyoncé!") != NameKey("beyoncé") || NameKey("AC/DC") != "acdc" {
		t.Fatal("NameKey should ignore case and punctuation")
	}
}

func newOffline() *Enricher {
	c, _ := OpenCache("")
	return New(false, "", c)
}

func TestInfer_CollaboratorsBeforeRelated(t *testing.T) {
	e := newOffline()
	called := false
	related := func(context.Context, string) ([]spotify.FullArtist, error) {
		called = true
		return nil, nil
	}
	got := e.Infer(context.Background(), []Artist{{ID: "a", Name: "A", Collaborators: [][]string{{"trip hop"}}}},
		Known{}, related, nil)
	if got["a"].Source != SourceCollaborators || !slices.Equal(got["a"].Genres, []string{"trip hop"}) || called {
		t.Fatalf("got %+v (related called: %v)", got["a"], called)
	}
}

func TestInfer_SpotifyRelatedVotes(t *testing.T) {
	e := newOffline()
	related := func(context.Context, string) ([]spotify.FullArtist, error) {
		return []spotify.FullArtist{
			{Genres: []string{"post-rock", "math rock"}},
			{Genres: []string{"post-rock"}},
			{Genres: []string{"ambient"}},
		}, nil
	}
	got := e.Infer(context.Background(), []Artist{{ID: "a", Name: "A"}}, Known{}, related, nil)
	if got["a"].Source != SourceSpotifyRelated || !slices.Equal(got["a"].Genres, []string{"post-rock"}) {
		t.Fatalf("got %+v", got["a"])
	}
}

func TestInfer_UnavailableRelatedIsDisabledOnce(t *testing.T) {
	e := newOffline()
	var calls atomic.Int32
	related := func(context.Context, string) ([]spotify.FullArtist, error) {
		calls.Add(1)
		return nil, spotify.Error{Status: 403, Message: "Forbidden"}
	}
	got := e.Infer(context.Background(), []Artist{{ID: "a"}, {ID: "b"}, {ID: "c"}}, Known{}, related, nil)
	if n := calls.Load(); n > 4 { // the four workers may each start a call before the first 403 lands
		t.Fatalf("related called %d times after a 403", n)
	}
	if len(got) != 3 || len(got["a"].Genres) != 0 {
		t.Fatalf("misses should still be recorded: %+v", got)
	}
}

func TestInfer_InterruptedArtistsAreNotRecorded(t *testing.T) {
	e := newOffline()
	ctx, cancel := context.WithCancel(context.Background())
	related := func(ctx context.Context, _ string) ([]spotify.FullArtist, error) {
		cancel()
		return nil, errors.Join(ctx.Err(), errors.New("canceled"))
	}
	got := e.Infer(ctx, []Artist{{ID: "a"}}, Known{}, related, nil)
	if _, ok := got["a"]; ok {
		t.Fatalf("an interrupted lookup must be retried later, got %+v", got)
	}
	if _, ok := e.cache.Get("a"); ok {
		t.Fatal("interrupted lookup was cached")
	}
}
