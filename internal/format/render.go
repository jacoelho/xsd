package format

import (
	"io"
	"strings"

	"github.com/jacoelho/xsd/pkg/xmlstream"
)

type xmlFormatter struct {
	w             io.Writer
	input         string
	tape          []formatEvent
	stack         []formatFrame
	topLevelItems int
}

type formatFrame struct {
	inline     bool
	wroteChild bool
}

func (f *xmlFormatter) format() error {
	// The reader emits no token for a byte order mark or an XML declaration.
	declaration := strings.TrimPrefix(f.input[:f.tape[0].start], "\xef\xbb\xbf")
	if declaration != "" {
		if err := f.prepareItem(); err != nil {
			return err
		}
		if err := writeNormalizedSource(f.w, declaration); err != nil {
			return err
		}
	}
	for _, event := range f.tape {
		if err := f.renderEvent(event); err != nil {
			return err
		}
	}
	return nil
}

func (f *xmlFormatter) renderEvent(event formatEvent) error {
	switch event.kind {
	case xmlstream.KindStart:
		return f.renderStart(event)
	case xmlstream.KindEnd:
		return f.renderEnd(event)
	case xmlstream.KindCharData:
		return f.renderChars(event)
	case xmlstream.KindComment, xmlstream.KindPI:
		return f.renderMisc(event)
	default:
		return tapeDefect("tape holds an unknown XML token")
	}
}

func (f *xmlFormatter) renderMisc(event formatEvent) error {
	if err := f.prepareItem(); err != nil {
		return err
	}
	if event.kind == xmlstream.KindComment {
		return writeSourceComment(f.w, f.input, event.start, event.end)
	}
	return writeSourcePI(f.w, f.input, event.start, event.end)
}

func (f *xmlFormatter) renderStart(event formatEvent) error {
	parentInline := len(f.stack) != 0 && f.stack[len(f.stack)-1].inline
	if err := f.prepareItem(); err != nil {
		return err
	}
	if err := writeSourceStart(f.w, f.input, event.start, event.end); err != nil {
		return err
	}
	f.stack = append(f.stack, formatFrame{
		inline: parentInline || event.inline,
	})
	return nil
}

func (f *xmlFormatter) renderEnd(event formatEvent) error {
	if strings.HasSuffix(f.input[event.start:event.end], "/>") {
		f.stack = f.stack[:len(f.stack)-1]
		return nil
	}
	frame := &f.stack[len(f.stack)-1]
	if !frame.inline && frame.wroteChild {
		if err := writeXMLIndent(f.w, len(f.stack)-1); err != nil {
			return err
		}
	}
	if err := writeSourceEnd(f.w, f.input, event.start, event.end); err != nil {
		return err
	}
	f.stack = f.stack[:len(f.stack)-1]
	return nil
}

func (f *xmlFormatter) renderChars(event formatEvent) error {
	if len(f.stack) == 0 {
		return nil
	}
	if !f.stack[len(f.stack)-1].inline {
		if !event.layout {
			return tapeDefect("tape holds content character data in a block element")
		}
		return nil
	}
	if err := f.prepareItem(); err != nil {
		return err
	}
	return writeNormalizedSource(f.w, f.input[event.start:event.end])
}

func (f *xmlFormatter) prepareItem() error {
	if len(f.stack) == 0 {
		if f.topLevelItems > 0 {
			if err := writeXMLIndent(f.w, 0); err != nil {
				return err
			}
		}
		f.topLevelItems++
		return nil
	}
	parent := &f.stack[len(f.stack)-1]
	if parent.inline {
		return nil
	}
	if err := writeXMLIndent(f.w, len(f.stack)); err != nil {
		return err
	}
	parent.wroteChild = true
	return nil
}

func writeXMLIndent(w io.Writer, depth int) error {
	if _, err := io.WriteString(w, "\n"); err != nil {
		return err
	}
	for range depth {
		if _, err := io.WriteString(w, "  "); err != nil {
			return err
		}
	}
	return nil
}
