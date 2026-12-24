package forward

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"time"
)

const (
	// arrangeTimeout bounds how long a cast waits for the index of its source to be read.
	arrangeTimeout = 20 * time.Second
	// boxWindow is read at once where boxes are looked for, so the short ones ahead of the media cost one request.
	boxWindow = 64 << 10
	// maxBoxes is how many top-level boxes are walked before a file is taken for one castor does not rearrange.
	maxBoxes = 64
	// maxHeld is the most of a file castor holds in memory: its index, and what comes before its media.
	maxHeld = 64 << 20
)

// IndexFirst answers as Handler does, with the index of an MP4 that keeps it last moved ahead of the media, for a
// device that may read a file from its start alone. Every other byte still comes from the origin as the device asks for it.
// moved is false for a source forwarded as it is: err says why, and is nil where the index came first already.
func IndexFirst(ctx context.Context, client *http.Client, source *url.URL, headers http.Header, contentType string, served map[string]string) (h http.Handler, moved bool, err error) {
	o := &origin{client: client, source: source, headers: headers}
	unchanged := handler(o, contentType, served, false)
	ctx, cancel := context.WithTimeout(ctx, arrangeTimeout)
	defer cancel()
	file, err := o.arrange(ctx)
	if err != nil || file == nil {
		return unchanged, false, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range served {
			w.Header().Set(k, v)
		}
		w.Header().Set("Content-Type", contentType)
		body := &reading{ctx: r.Context(), origin: o, file: file}
		defer body.close()
		http.ServeContent(w, r, "", time.Time{}, body)
		if body.err != nil && r.Context().Err() == nil {
			slog.InfoContext(r.Context(), "forward ended before the range did", "error", body.err)
		}
	}), true, nil
}

// arranged is a file laid out in another order than the origin keeps it.
type arranged struct {
	parts []part
	size  int64
}

// part is one run of an arranged file, starting at at: bytes castor holds, or the origin's own from from on.
type part struct {
	at, size int64
	held     []byte
	from     int64
}

// arrange lays an MP4 out with its index ahead of its media, nil where it already is.
func (o *origin) arrange(ctx context.Context) (*arranged, error) {
	var (
		window   []byte
		windowAt int64
		total    int64
		media    int64 = -1
	)
	at := int64(0)
	for range maxBoxes {
		if total > 0 && at >= total {
			return nil, errors.New("the file has no index")
		}
		if rest := windowAt + int64(len(window)) - at; rest < boxHeaderMax && (total == 0 || rest < total-at) {
			var err error
			if window, total, err = o.span(ctx, at, boxWindow); err != nil {
				return nil, err
			}
			windowAt = at
		}
		b, err := readBox(window[at-windowAt:], total-at)
		if err != nil {
			return nil, err
		}
		switch b.kind {
		case "mdat":
			if media < 0 {
				media = at
			}
		case "moof":
			return nil, errors.New("the file is fragmented")
		case "moov":
			if media < 0 {
				return nil, nil
			}
			return o.indexFirst(ctx, media, at, b, total)
		}
		at += b.size
	}
	return nil, errors.New("the file has too many boxes")
}

// indexFirst moves the index, the box b at index, ahead of the media that starts at media.
func (o *origin) indexFirst(ctx context.Context, media, index int64, b box, total int64) (*arranged, error) {
	if media+b.size > maxHeld {
		return nil, fmt.Errorf("the index is too large to hold: %d bytes", b.size)
	}
	var held []byte
	if media > 0 {
		before, _, err := o.span(ctx, 0, media)
		if err != nil {
			return nil, err
		}
		held = before
	}
	moov, _, err := o.span(ctx, index, b.size)
	if err != nil {
		return nil, err
	}
	if int64(len(held)) != media || int64(len(moov)) != b.size {
		return nil, io.ErrUnexpectedEOF
	}
	// What stood between the media's start and the index now stands an index further; the rest keeps its place.
	err = moveChunks(moov[b.header:], func(offset uint64) uint64 {
		if offset >= uint64(media) && offset < uint64(index) {
			return offset + uint64(b.size)
		}
		return offset
	})
	if err != nil {
		return nil, err
	}
	held = append(held, moov...)
	after := index + b.size
	return &arranged{size: total, parts: []part{
		{at: 0, size: int64(len(held)), held: held},
		{at: int64(len(held)), size: index - media, from: media},
		{at: after, size: total - after, from: after},
	}}, nil
}

// boxHeaderMax is the longest header an ISO BMFF box starts with: a size, a type, and a 64-bit size.
const boxHeaderMax = 16

// box is one ISO BMFF box by its header.
type box struct {
	kind         string
	header, size int64
}

// readBox reads the box b starts with, of a file or box with left bytes from there on.
func readBox(b []byte, left int64) (box, error) {
	if len(b) < 8 {
		return box{}, io.ErrUnexpectedEOF
	}
	out := box{kind: string(b[4:8]), header: 8, size: int64(binary.BigEndian.Uint32(b))}
	switch out.size {
	case 0:
		// The box runs to the end.
		out.size = left
	case 1:
		if len(b) < boxHeaderMax {
			return box{}, io.ErrUnexpectedEOF
		}
		size := binary.BigEndian.Uint64(b[8:])
		if size > math.MaxInt64 {
			return box{}, fmt.Errorf("the file has a malformed %q box", out.kind)
		}
		out.header, out.size = boxHeaderMax, int64(size)
	}
	if out.size < out.header || out.size > left {
		return box{}, fmt.Errorf("the file has a malformed %q box", out.kind)
	}
	return out, nil
}

// moveChunks rewrites where every chunk of media lies in the boxes b holds, an index or a part of one.
func moveChunks(b []byte, moved func(uint64) uint64) error {
	for len(b) >= 8 {
		bx, err := readBox(b, int64(len(b)))
		if err != nil {
			return err
		}
		body := b[bx.header:bx.size]
		switch bx.kind {
		case "trak", "mdia", "minf", "stbl":
			if err := moveChunks(body, moved); err != nil {
				return err
			}
		case "stco":
			err = moveOffsets(body, 4, func(entry []byte) error {
				to := moved(uint64(binary.BigEndian.Uint32(entry)))
				if to > math.MaxUint32 {
					return errors.New("the index has no room for the offsets of a file this long")
				}
				binary.BigEndian.PutUint32(entry, uint32(to))
				return nil
			})
		case "co64":
			err = moveOffsets(body, 8, func(entry []byte) error {
				binary.BigEndian.PutUint64(entry, moved(binary.BigEndian.Uint64(entry)))
				return nil
			})
		case "cmov", "mvex", "saio":
			// A compressed index, a fragmented file and encrypted media place their samples in other ways.
			return fmt.Errorf("the index holds a %q box, which castor does not move", bx.kind)
		}
		if err != nil {
			return err
		}
		b = b[bx.size:]
	}
	return nil
}

// moveOffsets calls move on each entry, width bytes wide, of a chunk offset box's body.
func moveOffsets(body []byte, width int, move func([]byte) error) error {
	// A full box: version and flags, then an entry count ahead of the entries.
	if len(body) < 8 || uint64(binary.BigEndian.Uint32(body[4:]))*uint64(width) > uint64(len(body)-8) {
		return errors.New("the index has a malformed chunk offset box")
	}
	entries := body[8 : 8+int(binary.BigEndian.Uint32(body[4:]))*width]
	for ; len(entries) > 0; entries = entries[width:] {
		if err := move(entries[:width]); err != nil {
			return err
		}
	}
	return nil
}

// span reads up to n bytes of the origin's file from at on, fewer where it ends, and how long the file is.
func (o *origin) span(ctx context.Context, at, n int64) ([]byte, int64, error) {
	resp, total, err := o.open(ctx, at, at+n-1)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Close()
	n = min(n, total-at)
	// The buffer grows with what arrives, so a length the origin only claims is never allocated.
	var b bytes.Buffer
	if _, err := io.CopyN(&b, resp, n); err != nil {
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return nil, 0, fmt.Errorf("reading the source: %w", err)
	}
	return b.Bytes(), total, nil
}

// open asks the origin for the bytes from first to last, and how long the file is.
func (o *origin) open(ctx context.Context, first, last int64) (io.ReadCloser, int64, error) {
	resp, err := o.fetch(ctx, http.MethodGet, fmt.Sprintf("bytes=%d-%d", first, last), true)
	if err != nil {
		return nil, 0, fmt.Errorf("reading the source: %w", err)
	}
	var from, to, total int64
	if resp.StatusCode != http.StatusPartialContent {
		err = fmt.Errorf("the origin answered a range with status %d", resp.StatusCode)
	} else if n, _ := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%d", &from, &to, &total); n != 3 || from != first || to >= total {
		err = fmt.Errorf("the origin answered a range with Content-Range %q", resp.Header.Get("Content-Range"))
	}
	if err != nil {
		resp.Body.Close()
		return nil, 0, err
	}
	return resp.Body, total, nil
}

// reading is one request's place in an arranged file: an io.ReadSeeker that asks the origin only for what is read.
type reading struct {
	ctx    context.Context
	origin *origin
	file   *arranged
	at     int64
	// body is the origin's answer from at on, nil until the part at at is read.
	body io.ReadCloser
	// err is what ended the reading early.
	err error
}

func (r *reading) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += r.at
	case io.SeekEnd:
		offset += r.file.size
	}
	if offset < 0 {
		return 0, errors.New("seeking before the file")
	}
	if offset != r.at {
		r.close()
		r.at = offset
	}
	return offset, nil
}

func (r *reading) Read(b []byte) (int, error) {
	for _, p := range r.file.parts {
		end := p.at + p.size
		if r.at >= end {
			continue
		}
		if p.held != nil {
			n := copy(b, p.held[r.at-p.at:])
			r.at += int64(n)
			return n, nil
		}
		if r.body == nil {
			from := p.from + r.at - p.at
			body, total, err := r.origin.open(r.ctx, from, p.from+p.size-1)
			if err == nil && total != r.file.size {
				body.Close()
				err = fmt.Errorf("the source changed length from %d to %d bytes", r.file.size, total)
			}
			if err != nil {
				r.err = err
				return 0, err
			}
			r.body = body
			r.origin.warm()
		}
		n, err := r.body.Read(b[:min(int64(len(b)), end-r.at)])
		r.at += int64(n)
		switch {
		case r.at == end:
			r.close()
			err = nil
		case errors.Is(err, io.EOF):
			err = io.ErrUnexpectedEOF
		}
		r.err = err
		return n, err
	}
	return 0, io.EOF
}

func (r *reading) close() {
	if r.body != nil {
		r.body.Close()
		r.body = nil
	}
}
