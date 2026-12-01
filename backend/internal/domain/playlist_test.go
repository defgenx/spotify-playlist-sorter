package domain

import "testing"

func TestManagedDescriptionRoundTrip(t *testing.T) {
	desc := ManagedDescription("My favourite songs", "r&b")
	// Spotify returns descriptions HTML-escaped.
	escaped := "My favourite songs [Managed by SpotifyPlaylistSorter] [genre:r&amp;b]"
	for _, d := range []string{desc, escaped} {
		managed, g := ParseManagedDescription(d)
		if !managed || g != "r&b" {
			t.Fatalf("ParseManagedDescription(%q) = %v, %q", d, managed, g)
		}
	}
	// Re-tagging must not stack tags.
	if again := ManagedDescription(desc, "jazz"); again != "My favourite songs [Managed by SpotifyPlaylistSorter] [genre:jazz]" {
		t.Fatalf("retag = %q", again)
	}
}

func TestParseManagedDescriptionLegacy(t *testing.T) {
	managed, g := ParseManagedDescription("Automatically organized rock tracks [Managed by SpotifyPlaylistSorter]")
	if !managed || g != "" {
		t.Fatalf("got %v, %q", managed, g)
	}
	if managed, _ := ParseManagedDescription("just a playlist"); managed {
		t.Fatal("untagged playlist reported as managed")
	}
}
