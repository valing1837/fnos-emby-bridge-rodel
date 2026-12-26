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

func TestShouldUseCloud302Range(t *testing.T) {
	const size = int64(1 << 30) // 1 GiB
	cases := []struct {
		name   string
		rangeH string
		want   bool
	}{
		{name: "full file", rangeH: "", want: true},
		{name: "start header", rangeH: "bytes=0-", want: false},
		{name: "start bounded header", rangeH: "bytes=0-65535", want: false},
		{name: "tail suffix", rangeH: "bytes=-1048576", want: false},
		{name: "tail near EOF", rangeH: "bytes=1072693248-", want: false},
		{name: "body", rangeH: "bytes=11850-", want: true},
		{name: "seek mid file", rangeH: "bytes=536870912-", want: true},
		{name: "malformed", rangeH: "nonsense", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldUseCloud302Range(tc.rangeH, size); got != tc.want {
				t.Fatalf("shouldUseCloud302Range(%q, %d) = %v; want %v", tc.rangeH, size, got, tc.want)
			}
		})
	}
}
