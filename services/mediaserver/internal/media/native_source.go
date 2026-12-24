package media

import "slices"

// Android extension: the Native quality, which leaves the source's own tracks to the receiver's verdict.

// CanHandOff reports whether a self-fetching device may be pointed at the source itself. A Native trial
// leaves the tracks, HDR included, to the receiver's verdict as a forwarded original does; an HLS source's
// observed segment envelope still has to be one the device names.
func (c Capabilities) CanHandOff(container string, p ProbeInfo, preserve bool) bool {
	if !preserve || !c.NativePlaybackTrial {
		return c.CanPlaySourceIn(container, p)
	}
	return (p.HasVideo() || p.HasAudio()) && slices.ContainsFunc(c.Formats, func(f FormatSupport) bool {
		return f.Transport.ContentType() == container &&
			f.ExtraSegments.supports(p.SourceSegments)
	})
}

// AcceptsOriginal reports whether the device may be given the source file itself. A Native trial
// leaves the tracks to the device's verdict, so only the container has to be one it names.
func (c Capabilities) AcceptsOriginal(container string, p ProbeInfo, preserve bool) bool {
	if preserve && c.NativePlaybackTrial {
		return (p.HasVideo() || p.HasAudio()) && slices.ContainsFunc(c.Formats, func(f FormatSupport) bool {
			return f.Transport.ContentType() == container
		})
	}
	return c.CanPlaySourceIn(container, p)
}
