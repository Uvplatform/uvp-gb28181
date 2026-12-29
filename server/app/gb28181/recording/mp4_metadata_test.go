package recording

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"uvplatform.com/uvp-gb28181/app/gb28181/mp4join/mp4fixture"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm"
)

type movieRanges struct {
	data     []byte
	requests int
}

func (m *movieRanges) DownloadFile(_ context.Context, _ string, span string) (*zlm.DownloadResponse, error) {
	m.requests++
	var start, end int
	if _, err := fmt.Sscanf(span, "bytes=%d-%d", &start, &end); err != nil {
		return nil, err
	}
	end = min(end, len(m.data)-1)
	if start > end {
		return nil, io.EOF
	}
	return &zlm.DownloadResponse{StatusCode: http.StatusPartialContent, Header: http.Header{"Content-Range": {fmt.Sprintf("bytes %d-%d/%d", start, end, len(m.data))}}, Body: io.NopCloser(bytes.NewReader(m.data[start : end+1]))}, nil
}

func TestProbeMP4Ranges(t *testing.T) {
	m := &movieRanges{data: mp4fixture.Fragment(mp4fixture.Spec{Samples: 1000, Handlers: []string{"vide"}})}
	size, ms, ok := ProbeMP4(context.Background(), m, "record.mp4")
	require.True(t, ok)
	require.EqualValues(t, len(m.data), size)
	require.EqualValues(t, 40000, ms)
	require.Equal(t, 2, m.requests)
	h := make([]byte, 32)
	h[0] = 1
	binary.BigEndian.PutUint32(h[20:], 90000)
	binary.BigEndian.PutUint64(h[24:], 135000)
	m.data = mp4fixture.RawBox("moov", mp4fixture.RawBox("mvhd", h))
	_, ms, ok = ProbeMP4(context.Background(), m, "record.mp4")
	require.True(t, ok)
	require.EqualValues(t, 1500, ms)
	for _, bad := range [][]byte{m.data[:24], mp4fixture.RawBox("mdat", h), mp4fixture.RawBox("moov", mp4fixture.RawBox("mvhd", make([]byte, 32))), {0, 0, 0, 1, 'm', 'o', 'o', 'v'}} {
		m.data = bad
		_, _, ok = ProbeMP4(context.Background(), m, "record.mp4")
		require.False(t, ok)
	}
}
