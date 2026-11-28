package tui

import (
	"bytes"
	"fmt"

	tea "charm.land/bubbletea/v2"
)

type lineMsg string

type doneMsg struct {
	summary string
	err     error
}

// operation runs one call off the program loop and hands its output over line by line.
type operation struct {
	lines chan string
	done  chan doneMsg
}

// start runs op in a goroutine; op returns the summary shown when it succeeds. A panic becomes the
// operation's error, since the program only recovers panics in Update and View.
func start(op func(w *lineWriter) (string, error)) *operation {
	o := &operation{lines: make(chan string, 64), done: make(chan doneMsg, 1)}
	go func() {
		w := &lineWriter{send: func(l string) { o.lines <- l }}
		var d doneMsg
		defer func() {
			if r := recover(); r != nil {
				d = doneMsg{err: fmt.Errorf("panic: %v", r)}
			}
			w.flush()
			close(o.lines)
			o.done <- d
		}()
		d.summary, d.err = op(w)
	}()
	return o
}

func (o *operation) next() tea.Cmd {
	return func() tea.Msg {
		if l, ok := <-o.lines; ok {
			return lineMsg(l)
		}
		return <-o.done
	}
}

// lineWriter buffers to a newline: operations print one line in several writes.
type lineWriter struct {
	send func(string)
	buf  []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		w.send(string(w.buf[:i]))
		w.buf = w.buf[i+1:]
	}
}

func (w *lineWriter) flush() {
	if len(w.buf) > 0 {
		w.send(string(w.buf))
		w.buf = nil
	}
}
