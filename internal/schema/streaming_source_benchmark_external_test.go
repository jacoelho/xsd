package schema_test

import (
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

const (
	streamingSchemaPrefix = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:annotation><xs:appinfo>`
	streamingSchemaSuffix = `</xs:appinfo></xs:annotation><xs:element name="root" type="xs:int"/></xs:schema>`
	streamingComment      = `<!--x-->`
)

var errStreamingReadBufferTooLarge = errors.New("streaming source received an oversized read buffer")

func BenchmarkCompileStreamingSource(b *testing.B) {
	for _, size := range []int{4 << 10, 1 << 20, 16 << 20} {
		b.Run(fmt.Sprintf("%dB", size), func(b *testing.B) {
			src := source.Opener("streaming-benchmark.xsd", func() (io.ReadCloser, error) {
				return io.NopCloser(newStreamingSchemaReader(size, 0, nil)), nil
			})
			b.SetBytes(int64(size))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := schema.Compile(schema.Options{}, []source.Source{src}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

type streamingReaderState struct {
	maxRead   int
	oversized bool
}

type streamingSchemaReader struct {
	state       *streamingReaderState
	prefix      []byte
	suffix      []byte
	payloadSize int64
	commentSize int64
	payloadPos  int64
	position    int64
	total       int64
	maxRead     int
}

func newStreamingSchemaReader(size, maxRead int, state *streamingReaderState) *streamingSchemaReader {
	prefix := []byte(streamingSchemaPrefix)
	suffix := []byte(streamingSchemaSuffix)
	if size < len(prefix)+len(suffix) {
		panic("streaming schema size is smaller than its fixed syntax")
	}
	return &streamingSchemaReader{
		state:       state,
		prefix:      prefix,
		suffix:      suffix,
		payloadSize: int64(size - len(prefix) - len(suffix)),
		commentSize: int64(size-len(prefix)-len(suffix)) / int64(len(streamingComment)) * int64(len(streamingComment)),
		total:       int64(size),
		maxRead:     maxRead,
	}
}

func (r *streamingSchemaReader) Read(p []byte) (int, error) {
	if r.maxRead > 0 && len(p) > r.maxRead {
		if r.state != nil {
			r.state.oversized = true
		}
		return 0, errStreamingReadBufferTooLarge
	}
	if r.state != nil && len(p) > r.state.maxRead {
		r.state.maxRead = len(p)
	}
	if r.position >= r.total {
		return 0, io.EOF
	}

	read := 0
	for read < len(p) && r.position < r.total {
		switch {
		case r.position < int64(len(r.prefix)):
			n := copy(p[read:], r.prefix[r.position:])
			read += n
			r.position += int64(n)
		case r.position < int64(len(r.prefix))+r.payloadSize && r.payloadPos < r.commentSize:
			patternOffset := r.payloadPos % int64(len(streamingComment))
			patternRemaining := int64(len(streamingComment)) - patternOffset
			n := min(int64(len(p)-read), min(r.commentSize-r.payloadPos, patternRemaining))
			for i := range n {
				p[read+int(i)] = streamingComment[patternOffset+i]
			}
			read += int(n)
			r.position += n
			r.payloadPos += n
		case r.position < int64(len(r.prefix))+r.payloadSize:
			n := min(int64(len(p)-read), r.payloadSize-r.payloadPos)
			for i := range n {
				p[read+int(i)] = 'x'
			}
			read += int(n)
			r.position += n
			r.payloadPos += n
		default:
			n := copy(p[read:], r.suffix[r.position-int64(len(r.prefix))-r.payloadSize:])
			read += n
			r.position += int64(n)
		}
	}
	return read, nil
}
