package emby

import "testing"

func TestSelectPrefetchUA(t *testing.T) {
	const (
		oldUA = "RodelPlayer/2.2612.22.0 (Windows NT 10.0.26200; x64)"
		newUA = "RodelPlayer/2.2612.28.0 (Windows NT 10.0.26200; x64)"
	)
	cases := []struct {
		name       string
		remembered string
		current    string
		want       string
		wantOK     bool
	}{
		{name: "first run uses current", current: newUA, want: newUA, wantOK: true},
		{name: "same client may prefetch", remembered: newUA, current: newUA, want: newUA, wantOK: true},
		{name: "client upgraded skips prefetch", remembered: oldUA, current: newUA, wantOK: false},
		{name: "empty current skips", remembered: oldUA, wantOK: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := selectPrefetchUA(tc.remembered, tc.current)
			if got != tc.want || ok != tc.wantOK {
				t.Fatalf("selectPrefetchUA(%q, %q) = (%q, %v); want (%q, %v)", tc.remembered, tc.current, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}
