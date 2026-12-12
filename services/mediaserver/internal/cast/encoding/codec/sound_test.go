package codec

import (
	"context"
	"errors"
	"testing"

	"github.com/stupside/castor/services/mediaserver/internal/encoder"
	"github.com/stupside/castor/services/mediaserver/internal/media"
)

// speakerInput is a rotated phone video, which no container castor serves can carry as it is, cast to a renderer
// whose only format is the sound-only contentType: the Native cast to a smart speaker that failed with [rotated].
func speakerInput(t *testing.T, transport media.Transport, sound media.Codec, contentType string) Inputs {
	t.Helper()
	in := originalInput(t)
	in.Probe.VideoRotation = 90
	in.Caps = media.Capabilities{Formats: []media.FormatSupport{{Transport: transport, Audio: media.AudioSupport{Codec: sound, MaxChannels: 2}}}}
	in.Into = testFormat(t, contentType)
	return in
}

func TestASpeakerIsSentTheSoundAloneOfAVideo(t *testing.T) {
	for _, tt := range []struct {
		name      string
		transport media.Transport
		sound     media.Codec
		into      string
		native    bool
		want      Action
		encodes   media.Codec
		refused   bool
	}{
		{name: "native AAC copied into ADTS", transport: media.TransportADTS, sound: media.CodecAAC, into: media.ADTS, native: true, want: CopyTrack},
		{name: "optimized AAC copied into ADTS", transport: media.TransportADTS, sound: media.CodecAAC, into: media.ADTS, want: CopyTrack},
		{name: "optimized AAC decoded into WAV", transport: media.TransportWAV, sound: media.CodecPCMS16LE, into: media.WAV, want: EncodeTrack, encodes: media.CodecPCMS16LE},
		{name: "native AAC is not converted for a WAV speaker", transport: media.TransportWAV, sound: media.CodecPCMS16LE, into: media.WAV, native: true, refused: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in := speakerInput(t, tt.transport, tt.sound, tt.into)
			in.PreserveSource = tt.native
			if !tt.native {
				in.Encoders = func(_ context.Context, c media.Codec, _ bool) (encoder.Encoder, bool) {
					t.Fatalf("a speaker's cast asked for a %s encoder: it plays no picture", c)
					return encoder.Encoder{}, false
				}
			}
			plan, err := Served(t.Context(), in)
			if tt.refused {
				if !errors.Is(err, media.ErrNativeIncompatible) {
					t.Fatalf("Served() = %+v, %v; want a Native refusal", plan, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Served() = %v; want the sound alone", err)
			}
			if plan.Video.Action() != OmitTrack || plan.Audio.Action() != tt.want {
				t.Fatalf("plan = video %s, audio %s; want video omitted, audio %s", plan.Video.Name(), plan.Audio.Name(), Track[AudioEncode]{action: tt.want}.Name())
			}
			if enc, ok := plan.Audio.Encode(); ok && (enc.Codec != tt.encodes || enc.Channels != 2) {
				t.Errorf("audio encodes %+v, want %s stereo", enc, tt.encodes)
			}
		})
	}
}

// The Native cast to the speaker reads its source once into a buffer first, which is planned before any delivery is:
// a rotated picture copied there was refused, so the buffer of a device that plays no picture keeps the sound alone.
func TestASpeakersBufferKeepsTheSoundAlone(t *testing.T) {
	for _, native := range []bool{true, false} {
		in := originalInput(t)
		in.PreserveSource = native
		in.Probe.VideoRotation = 90
		in.Caps = media.Capabilities{Formats: []media.FormatSupport{{Transport: media.TransportADTS, Audio: media.AudioSupport{Codec: media.CodecAAC, MaxChannels: 2}}}}
		plan, err := Floor(t.Context(), in)
		if err != nil || plan.Video.Action() != OmitTrack || plan.Audio.Action() != CopyTrack {
			t.Errorf("native=%t buffer = video %s, audio %s, %v; want the sound alone, copied", native, plan.Video.Name(), plan.Audio.Name(), err)
		}
	}
	// A television, or a device not known yet, still has its picture buffered.
	in := originalInput(t)
	in.Caps = media.Capabilities{}
	if plan, err := Floor(t.Context(), in); err != nil || plan.Video.Action() != CopyTrack {
		t.Errorf("buffer without a known device = video %s, %v; want the picture copied", plan.Video.Name(), err)
	}
}

// A television that also lists a format of sound alone still plays a picture: Served weighs its formats one at a
// time, and no one of them makes the device a speaker that is sent the sound of a video without it.
func TestATelevisionListingASoundOnlyFormatKeepsThePicture(t *testing.T) {
	for _, native := range []bool{true, false} {
		in := originalInput(t)
		in.PreserveSource = native
		in.Probe.VideoCodec = media.CodecHEVC
		in.Caps.Formats = append(in.Caps.Formats, media.FormatSupport{Transport: media.TransportMPEGTS, Audio: media.AudioSupport{Codec: media.CodecAAC, MaxChannels: 2}})
		if !native {
			in.Encoders = hostEncoders
		}
		plan, err := Served(t.Context(), in)
		switch {
		case native && !errors.Is(err, media.ErrNativeIncompatible):
			t.Errorf("native HEVC to an H.264 television = video %s, audio %s, %v; want a Native refusal, not its sound alone", plan.Video.Name(), plan.Audio.Name(), err)
		case !native && (err != nil || plan.Video.Action() != EncodeTrack):
			t.Errorf("optimized HEVC to an H.264 television = video %s, audio %s, %v; want the picture encoded", plan.Video.Name(), plan.Audio.Name(), err)
		}
	}
}
