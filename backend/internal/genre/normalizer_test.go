package genre

import "testing"

func TestPrimaryGenre(t *testing.T) {
	cases := []struct {
		name    string
		artists [][]string
		want    string
	}{
		{"none", nil, ""},
		{"primary artist weighs more", [][]string{{"techno"}, {"house"}}, "techno"},
		{"shared genre wins", [][]string{{"house", "techno"}, {"techno"}}, "techno"},
		{"specific beats generic on tie", [][]string{{"pop", "dream pop"}}, "dream pop"},
		{"first listed breaks remaining ties", [][]string{{"shoegaze", "dream pop"}}, "shoegaze"},
	}
	for _, tc := range cases {
		for i := 0; i < 20; i++ { // map iteration must not change the answer
			if got := PrimaryGenre(tc.artists); got != tc.want {
				t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
			}
		}
	}
}
