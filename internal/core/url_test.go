package core

import "testing"

func TestRemoveUTMParamsPreservesSemicolons(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  string
	}{
		{
			"https://example.org/?q=one;two&lang=en&utm_medium=email#part",
			"https://example.org/?lang=en&q=one%3Btwo#part",
		},
		{
			"https://example.org/?tag=a%3Bb&tag=c;d&flag",
			"https://example.org/?flag&tag=a%3Bb&tag=c%3Bd",
		},
	} {
		got, err := RemoveUTMParams(tc.input)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("RemoveUTMParams(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}
