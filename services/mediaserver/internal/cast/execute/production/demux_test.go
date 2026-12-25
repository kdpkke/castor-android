package production

import "testing"

func TestOnlyAFailedInputIsAFailedDemux(t *testing.T) {
	for _, tt := range []struct {
		line string
		want bool
	}{
		{"[in#0/hls @ 0x1] [error] Error during demuxing: Input/output error", true},
		{"[vost#0:0/h264_mediacodec @ 0x1] [enc:h264_mediacodec @ 0x2] [error] Error encoding a frame: Generic error in an external library", false},
		{"[h264_mediacodec @ 0x1] [error] Failed to configure the encoder", false},
		{"[in#0/hls @ 0x1] [warning] Error during demuxing: Input/output error", false},
	} {
		if got := DemuxFailed([]string{"frame=1", tt.line}); got != tt.want {
			t.Errorf("%q says the input failed %t, want %t", tt.line, got, tt.want)
		}
	}
}
