package recording

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"
)

// ProbeMP4 reads box headers and the movie clock, skipping mdat even for a
// trailing moov. Bound both request count and bytes for malformed/unfinished files.
func ProbeMP4(ctx context.Context, client ContentDownloader, path string) (size, durationMS int64, ok bool) {
	if client == nil || path == "" {
		return 0, 0, false
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	r := movieReader{ctx: ctx, client: client, path: path}
	if !r.fetch(0) {
		return 0, 0, false
	}
	start, end, found := r.find("moov", 0, r.size)
	if !found {
		return 0, 0, false
	}
	start, end, found = r.find("mvhd", start, end)
	if !found || end-start < 20 {
		return 0, 0, false
	}
	data := r.read(start, min(end-start, 32))
	if len(data) < 20 {
		return 0, 0, false
	}
	var scale, ticks uint64
	switch data[0] {
	case 0:
		scale = uint64(binary.BigEndian.Uint32(data[12:]))
		ticks = uint64(binary.BigEndian.Uint32(data[16:]))
		if ticks == math.MaxUint32 {
			return 0, 0, false
		}
	case 1:
		if len(data) < 32 {
			return 0, 0, false
		}
		scale = uint64(binary.BigEndian.Uint32(data[20:]))
		ticks = binary.BigEndian.Uint64(data[24:])
	default:
		return 0, 0, false
	}
	if scale == 0 || ticks == 0 || ticks/scale >= uint64(math.MaxInt64/int64(time.Second)) {
		return 0, 0, false
	}
	ms := int64((ticks/scale)*1000 + (ticks%scale*1000+scale/2)/scale)
	if ms <= 0 {
		return 0, 0, false
	}
	return r.size, ms, true
}

type movieReader struct {
	ctx          context.Context
	client       ContentDownloader
	path         string
	size, offset int64
	block        []byte
	requests     int
}

func (r *movieReader) fetch(off int64) bool {
	const blockSize = 4096
	if r.requests >= 8 || off < 0 || off > math.MaxInt64-blockSize {
		return false
	}
	r.requests++
	end := off + blockSize - 1
	if r.size != 0 {
		end = min(end, r.size-1)
	}
	resp, err := r.client.DownloadFile(r.ctx, r.path, fmt.Sprintf("bytes=%d-%d", off, end))
	if err != nil || resp == nil || resp.Body == nil {
		return false
	}
	defer resp.Body.Close()
	var size int64
	switch resp.StatusCode {
	case http.StatusPartialContent:
		var from, to int64
		h := resp.Header.Get("Content-Range")
		if !validContentRange(h) {
			return false
		}
		if _, err := fmt.Sscanf(h, "bytes %d-%d/%d", &from, &to, &size); err != nil || from != off || to != min(end, size-1) {
			return false
		}
	case http.StatusOK:
		if off != 0 {
			return false
		}
		size, err = strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
		if err != nil {
			return false
		}
	default:
		return false
	}
	if size <= off || (r.size != 0 && r.size != size) {
		return false
	}
	r.size, r.offset = size, off
	r.block = make([]byte, min(size-off, blockSize))
	_, err = io.ReadFull(resp.Body, r.block)
	return err == nil
}

func (r *movieReader) read(off, n int64) []byte {
	if off < 0 || n < 1 || n > 32 || off > r.size-n {
		return nil
	}
	if off < r.offset || off-r.offset > int64(len(r.block))-n {
		if !r.fetch(off) {
			return nil
		}
	}
	return r.block[off-r.offset : off-r.offset+n]
}

func (r *movieReader) find(kind string, off, end int64) (int64, int64, bool) {
	for i := 0; i < 64 && end-off >= 8; i++ {
		h := r.read(off, 8)
		if h == nil {
			break
		}
		length, header := int64(binary.BigEndian.Uint32(h)), int64(8)
		switch length {
		case 0:
			length = end - off
		case 1:
			ext := r.read(off+8, 8)
			if ext == nil {
				return 0, 0, false
			}
			length, header = int64(binary.BigEndian.Uint64(ext)), 16
		}
		if length < header || length > end-off {
			break
		}
		if string(h[4:]) == kind {
			return off + header, off + length, true
		}
		off += length
	}
	return 0, 0, false
}
