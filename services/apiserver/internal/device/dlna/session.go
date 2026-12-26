package dlna

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"sync/atomic"
	"time"

	mediav1 "github.com/stupside/castor/gen/castor/media/v1"

	"github.com/huin/goupnp"
	"github.com/huin/goupnp/soap"

	"github.com/stupside/castor/services/apiserver/internal/device"
)

// actionTimeout keeps an unresponsive device from wedging an AVTransport action.
const actionTimeout = 10 * time.Second

// session is a device driven over AVTransport with a generic client, since goupnp av1 hardcodes the :1 URN.
type session struct {
	transport goupnp.ServiceClient
	caps      *mediav1.Capabilities
	// sinks is how the device names each container it accepts.
	sinks map[mediav1.Container]sinkEntry
	// played is the stream castor last handed the renderer, nil before any.
	played atomic.Pointer[handed]
	// patience is how long Play may stay unanswered, zero for no longer than any other action (Android extension).
	patience time.Duration
}

// handed is one stream castor handed the renderer, the one castor handed before it, and whether its playhead was seen moving.
type handed struct {
	uri, before string
	seekable    bool
	// file is a source the renderer seeks by its bytes.
	file bool
	// moved is set once the playhead was seen moving, before which its 0:00:00 says nothing.
	moved atomic.Bool
}

func (s *session) Capabilities() *mediav1.Capabilities { return s.caps }

// name is the device's FriendlyName, else its location.
func (s *session) name() string {
	var friendly, location string
	if s.transport.RootDevice != nil {
		friendly = s.transport.RootDevice.Device.FriendlyName
	}
	if s.transport.Location != nil {
		location = s.transport.Location.String()
	}
	return cmp.Or(friendly, location, "DLNA device")
}

var _ device.Device = (*session)(nil)

const (
	transportLockedAttempts = 5
	transportLockedDelay    = 300 * time.Millisecond
	// pauseRetryDelay is how long a renderer that refused Pause while it plays is left before it is asked once more.
	pauseRetryDelay = 300 * time.Millisecond
)

// Play hands over one video resource, announcing the caption to show beside it when there is one.
func (s *session) Play(ctx context.Context, playback device.Playback) error {
	entry, ok := s.sinks[playback.Container()]
	if !ok {
		return fmt.Errorf("the device does not advertise container %v", playback.Container())
	}
	samsung := samsungRenderer(s.transport.RootDevice)
	metadata, err := buildDIDLMetadata(entry, playback, samsung)
	if err != nil {
		return fmt.Errorf("building DIDL-Lite metadata: %w", err)
	}
	direct := playback.Play.GetSource().GetDirect()
	if caption := shownCaption(playback.Play.GetCaptions()); caption != nil {
		mode := "res"
		if samsung && caption.GetFormat() == mediav1.CaptionFormat_CAPTION_FORMAT_SRT {
			mode = "res+sec"
		}
		slog.InfoContext(ctx, "dlna announcing caption", "device", s.name(), "format", caption.GetFormat(),
			"mode", mode, "caption_url", captionLogURL(caption.GetUrl()))
	} else {
		slog.InfoContext(ctx, "dlna no caption to announce", "device", s.name())
	}
	resumeAt := playback.Play.GetSource().GetResumeAt().AsDuration()
	if !direct {
		slog.DebugContext(ctx, "DIDL metadata", "xml", metadata)
	}

	setURI := &struct {
		InstanceID         string
		CurrentURI         string
		CurrentURIMetaData string
	}{"0", playback.URL.String(), metadata}
	set := func() error { return s.action(ctx, "SetAVTransportURI", setURI) }
	err = retryTransportLocked(ctx, set)
	// A renderer may refuse a new stream while paused, so it is stopped first.
	if upnpError(err, transitionUnavailable) && s.stop(ctx) == nil {
		err = retryTransportLocked(ctx, set)
	}
	if err != nil {
		return fmt.Errorf("setting transport URI: %w", err)
	}
	var before string
	if last := s.played.Load(); last != nil {
		before = last.uri
	}
	file := playback.Play.GetSource() != nil
	s.played.Store(&handed{
		uri: playback.URL.String(), before: before, file: file,
		seekable: playback.Duration() > 0 && (file || playback.Play.GetPlaylist() != nil || playback.Play.GetProgressive().GetRuntime().GetSeek() == mediav1.DeviceCommand_Play_Runtime_SEEK_TIME),
	})

	if err := s.startPlayback(ctx, playback.URL); err != nil {
		// A renderer slow to fetch the origin may leave Play unanswered; its state says whether it started.
		unanswered := errors.Is(err, context.DeadlineExceeded) && !upnpError(err, transitionUnavailable) && !upnpError(err, transportLocked)
		if !direct || !unanswered || ctx.Err() != nil {
			return fmt.Errorf("starting playback: %w", err)
		}
	}
	if direct || resumeAt > 0 {
		return s.startWhole(ctx, playback.URL, resumeAt)
	}
	return nil
}

// Only log the local publication. Externally supplied URLs may carry credentials.
func captionLogURL(value string) string {
	u, err := url.Parse(value)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "[redacted]"
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return u.String()
	}
	return "[external URL]"
}

// resumeWait is how long a renderer is given to reach the position its file is resumed at: its seek, and to say it is there.
const resumeWait = seekPatience + 5*time.Second

// startWhole confirms that the renderer plays the source's whole file, and moves it to resumeAt.
func (s *session) startWhole(ctx context.Context, streamURL *url.URL, resumeAt time.Duration) error {
	if err := s.awaitWholeStart(ctx, streamURL); err != nil || resumeAt <= 0 {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, resumeWait)
	defer cancel()
	sought := time.Now()
	if err := s.Seek(ctx, resumeAt); err != nil {
		return fmt.Errorf("resuming the source file: %w", err)
	}
	// A renderer can acknowledge Seek and keep playing from the beginning.
	polls := time.NewTicker(300 * time.Millisecond)
	defer polls.Stop()
	for {
		if head, err := s.Position(ctx); err == nil && reached(head.At, resumeAt, sought) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("confirming the source file resumed at %s: %w", resumeAt.Truncate(time.Second), context.Cause(ctx))
		case <-polls.C:
		}
	}
}

// An acknowledgement is not proof that the renderer can download the origin.
func (s *session) awaitWholeStart(ctx context.Context, streamURL *url.URL) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	polls := time.NewTicker(500 * time.Millisecond)
	defer polls.Stop()
	for {
		info, err := s.transportInfo(ctx)
		started := info.CurrentTransportState == statePlaying || info.CurrentTransportState == statePaused
		if err == nil && (started || info.CurrentTransportStatus == transportStatusError) {
			if uri, err := s.currentURI(ctx); err == nil && ctx.Err() == nil && uri == streamURL.String() {
				if info.CurrentTransportStatus == transportStatusError {
					return errors.New("the renderer could not play the origin URL")
				}
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for the renderer to play the origin URL: %w", context.Cause(ctx))
		case <-polls.C:
		}
	}
}

// playingStream confirms both playback and the resource, since an older stream playing is not success.
func (s *session) playingStream(ctx context.Context, streamURL *url.URL) bool {
	ctx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	state, err := s.playState(ctx, streamURL, false)
	return err == nil && state == statePlaying
}

func (s *session) holdsURI(ctx context.Context, streamURL *url.URL) error {
	uri, err := s.currentURI(ctx)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if err != nil {
		return err
	}
	if uri != streamURL.String() {
		return errors.New("renderer holds a different URI")
	}
	return nil
}

// currentURI is the stream the renderer holds now, whoever handed it.
func (s *session) currentURI(ctx context.Context) (string, error) {
	var response struct{ CurrentURI string }
	err := s.transport.SOAPClient.PerformActionCtx(ctx, s.transport.Service.ServiceType,
		"GetMediaInfo", &struct{ InstanceID string }{"0"}, &response)
	return response.CurrentURI, err
}

// shownCaption is the one caption a renderer is told of: the default, else the first.
func shownCaption(captions []*mediav1.DeviceCommand_Caption) *mediav1.DeviceCommand_Caption {
	for _, c := range captions {
		if c.GetDefault() {
			return c
		}
	}
	if len(captions) > 0 {
		return captions[0]
	}
	return nil
}

func (s *session) Pause(ctx context.Context) error {
	pause := func() error { return s.action(ctx, "Pause", &struct{ InstanceID string }{"0"}) }
	err := pause()
	// A Samsung UE50RU7170 has Pause, and refuses it for a stream it does not take for one it can hold, each time. One
	// refused between two states is asked for again, and only a renderer that plays on through both cannot pause this.
	playsOn := upnpError(err, transitionUnavailable) && s.playsOn(ctx)
	if playsOn {
		select {
		case <-ctx.Done():
			return fmt.Errorf("pausing playback: %w", errors.Join(err, context.Cause(ctx)))
		case <-time.After(pauseRetryDelay):
		}
		err = pause()
		playsOn = upnpError(err, transitionUnavailable) && s.playsOn(ctx)
	}
	// A renderer without Pause, as Gigaset's speakers, answers it as an action it does not have: castor holds it another way.
	if playsOn || upnpError(err, invalidAction) || upnpError(err, optionalActionNotImplemented) {
		err = fmt.Errorf("%w: %w", device.ErrUnsupportedControl, err)
	}
	if err != nil {
		return fmt.Errorf("pausing playback: %w", err)
	}
	return nil
}

// playsOn is whether the renderer still plays after it refused a pause, logged with the actions it says it takes now.
func (s *session) playsOn(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	info, err := s.transportInfo(ctx)
	var allowed struct{ Actions string }
	asked := s.transport.SOAPClient.PerformActionCtx(ctx, s.transport.Service.ServiceType,
		"GetCurrentTransportActions", &struct{ InstanceID string }{"0"}, &allowed)
	slog.InfoContext(ctx, "the renderer refused to pause", "device", s.name(), "state", info.CurrentTransportState,
		"state_error", err, "actions", allowed.Actions, "actions_error", asked)
	return err == nil && info.CurrentTransportState == statePlaying
}

func (s *session) Resume(ctx context.Context) error {
	if err := s.sendPlay(ctx); err != nil {
		return fmt.Errorf("resuming playback: %w", err)
	}
	return nil
}

func retryTransportLocked(ctx context.Context, do func() error) error {
	var err error
	for attempt := 1; ; attempt++ {
		if cause := context.Cause(ctx); cause != nil {
			return errors.Join(err, cause)
		}
		err = do()
		if !upnpError(err, transportLocked) || attempt == transportLockedAttempts {
			return err
		}
		slog.DebugContext(ctx, "transport locked, retrying action", "attempt", attempt+1)
		select {
		case <-ctx.Done():
			return errors.Join(err, context.Cause(ctx))
		case <-time.After(transportLockedDelay):
		}
	}
}

// AVTransport error codes.
const (
	// invalidAction and optionalActionNotImplemented are a renderer without the action it was asked.
	invalidAction                = 401
	actionFailed                 = 501
	optionalActionNotImplemented = 602
	transitionUnavailable        = 701
	transportLocked              = 705
)

func upnpError(err error, code int) bool {
	fault, ok := errors.AsType[*soap.SOAPFaultError](err)
	return ok && fault.Detail.UPnPError.Errorcode == code
}

// action performs a SOAP action namespaced to the service version the device published.
func (s *session) action(ctx context.Context, name string, request any) error {
	ctx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	return s.perform(ctx, name, request)
}

// perform sends one action for as long as ctx allows, recording how long the renderer took to answer it.
func (s *session) perform(ctx context.Context, name string, request any) error {
	sent := time.Now()
	err := s.transport.SOAPClient.PerformActionCtx(
		ctx, s.transport.Service.ServiceType, name, request, nil)
	// goupnp formats HTTP errors with %v, so preserve the context cause structurally.
	if err != nil && ctx.Err() != nil {
		err = errors.Join(err, context.Cause(ctx))
	}
	slog.DebugContext(ctx, "dlna action", "device", s.name(), "action", name,
		"elapsed", time.Since(sent).Round(time.Millisecond), "error", err)
	return err
}

const transportQuery = "GetTransportInfo"

// idlePolls is how many polls in a row a device may sit stopped with nothing playing before it is taken to have refused the stream.
const idlePolls = 15

// transportState is AVTransport's TransportState.
type transportState string

const (
	statePlaying       transportState = "PLAYING"
	statePaused        transportState = "PAUSED_PLAYBACK"
	stateRecording     transportState = "RECORDING"
	stateStopped       transportState = "STOPPED"
	stateTransitioning transportState = "TRANSITIONING"
	stateNoMedia       transportState = "NO_MEDIA_PRESENT"
)

func (t transportState) active() bool {
	return t == statePlaying || t == statePaused || t == stateRecording
}

// idle is a renderer holding no stream.
func (t transportState) idle() bool { return t == stateStopped || t == stateNoMedia }

// phase is what a transport state says of the stream the renderer was handed.
func (t transportState) phase() device.Phase {
	switch {
	case t.active():
		return device.Holding
	case t.idle():
		return device.Idle
	}
	return device.Settling
}

// transportStatusError is AVTransport's TransportStatus of a renderer that failed.
const transportStatusError = "ERROR_OCCURRED"

// AwaitEnd polls AVTransport because UPnP families share no dependable event subscription.
func (s *session) AwaitEnd(ctx context.Context) error {
	return awaitTransportEnd(ctx, s.name(), s.transportInfo)
}

// awaitTransportEnd runs AVTransport's polls through the playback lifecycle every polled family shares.
func awaitTransportEnd(ctx context.Context, name string, poll func(context.Context) (transportInfo, error)) error {
	return device.AwaitPlayback(ctx, familyType, name, transportQuery, transportPoll(poll))
}

// transportPoll is AVTransport as a polled device.
type transportPoll func(context.Context) (transportInfo, error)

func (p transportPoll) Read(ctx context.Context) (device.Reading, error) {
	info, err := p(ctx)
	if err != nil {
		return device.Reading{}, err
	}
	reading := device.Reading{Phase: info.CurrentTransportState.phase(), Observed: string(info.CurrentTransportState)}
	if info.CurrentTransportStatus == transportStatusError {
		reading.Fault = &device.PlaybackError{Err: fmt.Errorf("the device went %s with transport status %s", info.CurrentTransportState, info.CurrentTransportStatus)}
	}
	return reading, nil
}

func (transportPoll) Patience() device.Patience { return device.IdlePolls(idlePolls) }

func (transportPoll) Refusal(device.Reading) error {
	return fmt.Errorf("the device refused the stream: it stayed stopped for %d polls without playing", idlePolls)
}

type transportInfo struct {
	CurrentTransportState  transportState
	CurrentTransportStatus string
}

func (s *session) transportInfo(ctx context.Context) (transportInfo, error) {
	var response transportInfo
	err := s.transport.SOAPClient.PerformActionCtx(ctx, s.transport.Service.ServiceType,
		transportQuery, &struct{ InstanceID string }{"0"}, &response)
	return response, err
}

// Stop ends castor's stream; one another sender handed the renderer since is left alone.
func (s *session) Stop(ctx context.Context) error {
	played := s.played.Load()
	if played == nil {
		return nil
	}
	asking, cancel := context.WithTimeout(ctx, actionTimeout)
	uri, err := s.currentURI(asking)
	cancel()
	if err == nil && uri != "" && uri != played.uri {
		slog.DebugContext(ctx, "the renderer plays a stream castor did not hand it, so castor does not stop it", "device", s.name())
		return nil
	}
	return s.stop(ctx)
}

// stop ends whatever the renderer plays.
func (s *session) stop(ctx context.Context) error {
	err := s.action(ctx, "Stop", &struct{ InstanceID string }{"0"})
	// A renderer may refuse Stop while it holds nothing, which is stopped already.
	if upnpError(err, transitionUnavailable) {
		ctx, cancel := context.WithTimeout(ctx, actionTimeout)
		defer cancel()
		if info, _ := s.transportInfo(ctx); info.CurrentTransportState.idle() {
			return nil
		}
	}
	if err != nil {
		return fmt.Errorf("stopping playback: %w", err)
	}
	return nil
}

func (s *session) Close() error {
	return nil
}
