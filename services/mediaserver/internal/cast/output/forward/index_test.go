package forward

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// bx is an ISO BMFF box holding bodies.
func bx(kind string, bodies ...[]byte) []byte {
	body := bytes.Join(bodies, nil)
	return append(append(binary.BigEndian.AppendUint32(nil, uint32(8+len(body))), kind...), body...)
}

// offsets is a chunk offset box, stco or co64 by its width.
func offsets(width int, at ...int) []byte {
	body := binary.BigEndian.AppendUint32(make([]byte, 4), uint32(len(at)))
	for _, o := range at {
		if width == 8 {
			body = binary.BigEndian.AppendUint64(body, uint64(o))
		} else {
			body = binary.BigEndian.AppendUint32(body, uint32(o))
		}
	}
	return bx(map[int]string{4: "stco", 8: "co64"}[width], body)
}

func trak(table []byte) []byte {
	return bx("trak", bx("tkhd", make([]byte, 84)), bx("mdia", bx("minf", bx("stbl", bx("stsd", make([]byte, 8)), table))))
}

// chunkSize is what every chunk of the test files holds: its own name, repeated.
const chunkSize = 1000

func chunk(name byte) []byte { return bytes.Repeat([]byte{name}, chunkSize) }

// indexLast is an MP4 as a muxer without faststart writes it: two tracks interleaved as chunks a to d, then the index,
// then a box of its own.
func indexLast() []byte {
	start := bx("ftyp", []byte("isomiso2"))
	media := bx("mdat", chunk('a'), chunk('b'), chunk('c'), chunk('d'))
	at := len(start) + 8
	index := bx("moov", bx("mvhd", make([]byte, 100)),
		trak(offsets(4, at, at+2*chunkSize)), trak(offsets(8, at+chunkSize, at+3*chunkSize)), bx("udta", make([]byte, 4)))
	return bytes.Join([][]byte{start, media, index, bx("free", []byte("the end"))}, nil)
}

// playedFromStart is what a device that reads a file from its start alone plays: the first byte of each chunk the
// index names, by track. It fails on media it meets before any index, as the TV does.
func playedFromStart(file []byte) (string, error) {
	var played []string
	var walk func(b []byte)
	walk = func(b []byte) {
		for len(b) >= 8 {
			size, kind := int(binary.BigEndian.Uint32(b)), string(b[4:8])
			body := b[8:size]
			switch kind {
			case "trak", "mdia", "minf", "stbl":
				walk(body)
			case "stco", "co64":
				width := map[string]int{"stco": 4, "co64": 8}[kind]
				var names []byte
				for e := body[8:]; len(e) > 0; e = e[width:] {
					at := uint64(0)
					for _, v := range e[:width] {
						at = at<<8 | uint64(v)
					}
					c := file[at : at+chunkSize]
					if !bytes.Equal(c, chunk(c[0])) {
						c = []byte("?")
					}
					names = append(names, c[0])
				}
				played = append(played, string(names))
			}
			b = b[size:]
		}
	}
	for b := file; len(b) >= 8; b = b[binary.BigEndian.Uint32(b):] {
		switch size := binary.BigEndian.Uint32(b); string(b[4:8]) {
		case "moov":
			walk(b[8:size])
			return strings.Join(played, " "), nil
		case "mdat":
			return "", fmt.Errorf("format not supported: media before any index")
		}
	}
	return "", fmt.Errorf("format not supported: no index")
}

// origins serves file with byte ranges and counts the bytes it was asked for.
func origins(t *testing.T, file []byte) (*url.URL, *atomic.Int64) {
	t.Helper()
	var sent atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://player.example/" {
			http.Error(w, "hotlinked", http.StatusForbidden)
			return
		}
		http.ServeContent(counting{w, &sent}, r, "movie", time.Time{}, bytes.NewReader(file))
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL + "/movie")
	return u, &sent
}

type counting struct {
	http.ResponseWriter
	sent *atomic.Int64
}

func (c counting) Write(b []byte) (int, error) {
	c.sent.Add(int64(len(b)))
	return c.ResponseWriter.Write(b)
}

var referer = http.Header{"Referer": {"https://player.example/"}}

func TestADeviceThatNeverAsksForAFilesEndPlaysAnMP4WhoseIndexIsThere(t *testing.T) {
	file := indexLast()
	at, _ := origins(t, file)
	served := map[string]string{"Accept-Ranges": "none", "transferMode.dlna.org": "Streaming"}
	h, moved, err := IndexFirst(t.Context(), http.DefaultClient, at, referer, "video/mp4", served)
	if err != nil || !moved {
		t.Fatalf("moved %v, %v: want the index moved", moved, err)
	}
	// The same device on the file as it is: what this is for.
	if _, err := playedFromStart(file); err == nil {
		t.Fatal("the test's device played a file whose index is last")
	}
	device := httptest.NewServer(h)
	defer device.Close()

	resp, err := http.Get(device.URL)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d, %v", resp.StatusCode, err)
	}
	if played, err := playedFromStart(got); err != nil || played != "ac bd" {
		t.Fatalf("the device played %q, %v: want each track's own chunks, ac and bd", played, err)
	}
	if len(got) != len(file) || !bytes.HasSuffix(got, []byte("the end")) {
		t.Errorf("served %d bytes, want the source's %d with what followed the index still last", len(got), len(file))
	}
	h2 := resp.Header
	if h2.Get("Accept-Ranges") != "bytes" || h2.Get("transferMode.dlna.org") != "Streaming" || h2.Get("Content-Type") != "video/mp4" {
		t.Errorf("headers %v, want the device's own beside byte ranges", h2)
	}
	head, err := http.Head(device.URL)
	if err != nil {
		t.Fatal(err)
	}
	head.Body.Close()
	if head.StatusCode != http.StatusOK || head.ContentLength != int64(len(file)) {
		t.Errorf("HEAD status %d length %d, want the whole file's %d", head.StatusCode, head.ContentLength, len(file))
	}

	// A seek lands on the same bytes wherever it begins and ends: in the index, across each border, and at the end.
	for from := 0; from < len(got); from += 97 {
		for _, size := range []int{1, 150, 2500} {
			to := min(from+size, len(got)) - 1
			status, body := ranged(t, device.URL, fmt.Sprintf("%d-%d", from, to))
			if status != http.StatusPartialContent || body != string(got[from:to+1]) {
				t.Fatalf("range %d-%d: status %d, %d bytes that differ from the file served whole", from, to, status, len(body))
			}
		}
	}
	if status, body := ranged(t, device.URL, fmt.Sprintf("%d-", len(got))); status != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("a range past the end: status %d %q, want 416", status, body)
	}
}

func TestASeekInAnArrangedFileReadsOnlyFromThere(t *testing.T) {
	start, body := bx("ftyp", []byte("isom")), make([]byte, 8<<20)
	file := bytes.Join([][]byte{start, bx("mdat", body), bx("moov", trak(offsets(4, len(start)+8)))}, nil)
	at, sent := origins(t, file)
	h, moved, err := IndexFirst(t.Context(), http.DefaultClient, at, referer, "video/mp4", nil)
	if err != nil || !moved {
		t.Fatalf("moved %v, %v: want the index moved", moved, err)
	}
	if n := sent.Load(); n > 2*boxWindow+1024 {
		t.Errorf("reading the index took %d bytes of a %d-byte file", n, len(file))
	}
	device := httptest.NewServer(h)
	defer device.Close()
	sent.Store(0)
	if status, body := ranged(t, device.URL, fmt.Sprintf("%d-", len(file)-1000)); status != http.StatusPartialContent || len(body) != 1000 {
		t.Fatalf("status %d, %d bytes: want the last 1000", status, len(body))
	}
	if n := sent.Load(); n != 1000 {
		t.Errorf("the origin sent %d bytes for the last 1000", n)
	}
}

func TestAFileCastorDoesNotArrangeIsForwardedAsItIs(t *testing.T) {
	last := indexLast()
	media := bx("mdat", chunk('a'))
	first := bytes.Join([][]byte{bx("ftyp", nil), bx("moov", trak(offsets(4, 0))), media}, nil)
	full := make([]byte, 8)
	binary.BigEndian.PutUint32(full[4:], 1<<30)
	for name, c := range map[string]struct {
		file   []byte
		reason string
	}{
		"its index already first": {first, ""},
		"fragmented":              {bytes.Join([][]byte{media, bx("moof", nil)}, nil), "fragmented"},
		"no index":                {bytes.Join([][]byte{bx("ftyp", nil), media}, nil), "no index"},
		"a compressed index":      {append(bytes.Clone(media), bx("moov", bx("cmov", nil))...), "cmov"},
		"cut short":               {last[:len(last)-40], "malformed"},
		"a lying offset table":    {append(bytes.Clone(media), bx("moov", bx("stco", full))...), "malformed"},
		"no MP4":                  {bytes.Repeat([]byte("castor"), 500), "malformed"},
	} {
		t.Run(name, func(t *testing.T) {
			at, _ := origins(t, c.file)
			h, moved, err := IndexFirst(t.Context(), http.DefaultClient, at, referer, "video/mp4", nil)
			if moved || (err == nil) != (c.reason == "") || err != nil && !strings.Contains(err.Error(), c.reason) {
				t.Fatalf("moved %v, %v: want it left alone, saying %q", moved, err, c.reason)
			}
			device := httptest.NewServer(h)
			defer device.Close()
			resp, err := http.Get(device.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if got, _ := io.ReadAll(resp.Body); !bytes.Equal(got, c.file) {
				t.Errorf("served %d bytes that differ from the source's %d", len(got), len(c.file))
			}
		})
	}
}

func TestAnOriginWithoutByteRangesIsForwardedAsItIs(t *testing.T) {
	file := indexLast()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(file) }))
	defer origin.Close()
	at, _ := url.Parse(origin.URL)
	if _, moved, err := IndexFirst(t.Context(), http.DefaultClient, at, nil, "video/mp4", nil); moved || err == nil {
		t.Fatalf("moved %v, %v: want it left alone, saying the origin has no ranges", moved, err)
	}
}

func TestOffsetsThatOutgrowTheirTableLeaveTheIndexWhereItIs(t *testing.T) {
	index := trak(offsets(4, 1<<32-10))
	if err := moveChunks(index, func(at uint64) uint64 { return at + 100 }); err == nil {
		t.Fatal("a 32-bit offset wrapped around")
	}
}
