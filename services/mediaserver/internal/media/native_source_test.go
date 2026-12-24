package media

import "testing"

// Android extension: the Native quality leaves the tracks to the receiver, but not a segment encoding it never named.
func TestANativeHandOffStillNeedsEverySegmentEncoding(t *testing.T) {
	device := Capabilities{NativePlaybackTrial: true, Formats: []FormatSupport{
		{Transport: TransportHLS, Video: VideoSupport{Codec: CodecH264}, ExtraSegments: SegmentEncodings{"one"}},
	}}
	source := ProbeInfo{VideoCodec: CodecHEVC, VideoBitDepth: 10, VideoHDR: true, SourceSegments: SegmentEncodings{"one"}}
	if device.CanHandOff(HLS, source, false) || !device.CanHandOff(HLS, source, true) {
		t.Fatal("only a Native cast leaves the source's tracks to the receiver")
	}
	source.SourceSegments.Add("two")
	if device.CanHandOff(HLS, source, true) {
		t.Fatal("handed off segments in an encoding the receiver never named")
	}
	device.Formats[0].ExtraSegments.Add("two")
	if !device.CanHandOff(HLS, source, true) {
		t.Fatal("the receiver names every observed encoding")
	}
}
