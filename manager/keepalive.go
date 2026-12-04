package manager

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

// Reasoning models can think for minutes before the first word, and many
// clients (agent tools, chat apps) and proxies drop a connection that stays
// silent for a minute or two, then report "network unstable". While a
// streaming reply is silent, a comment line (": keep-alive") is sent every
// keepAliveInterval. SSE parsers ignore comments, so clients see nothing,
// but the connection stays open.
//
// On /v1/chat/completions the first keep-alive also commits the 200 status,
// so it is only sent after a full interval: errors that come back sooner
// (bad key, no points, unknown model, upstream refusal) still get their
// proper status code.
var streamKeepAlive = 15 * time.Second

// keepAliveInterval is streamKeepAlive, or "keepalive" (seconds) from the
// config.
func keepAliveInterval() time.Duration {
	if seconds := viper.GetInt("keepalive"); seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	return streamKeepAlive
}

// writeKeepAlive sends one keep-alive comment, starting the event stream if
// nothing was written yet.
func writeKeepAlive(c *gin.Context) error {
	if !c.Writer.Written() {
		header := c.Writer.Header()
		header.Set("Content-Type", "text/event-stream")
		header.Set("Cache-Control", "no-cache")
		header.Set("X-Accel-Buffering", "no")
	}
	if _, err := c.Writer.WriteString(": keep-alive\n\n"); err != nil {
		return err
	}
	c.Writer.Flush()
	return nil
}

// clientGone is closed when the client hangs up (nil without a request, as
// in tests).
func clientGone(c *gin.Context) <-chan struct{} {
	if c.Request == nil {
		return nil
	}
	return c.Request.Context().Done()
}

type sseLine struct {
	data []byte
	err  error
}

// copySSE copies an upstream event stream to the client line by line,
// passing every "data:" payload to onData. It flushes after each event,
// sends keep-alive comments between events while the upstream is silent,
// and cancels the upstream request when the client goes away. It returns
// the write or read error that ended the copy (nil when the upstream
// finished normally).
func copySSE(c *gin.Context, body io.Reader, cancel context.CancelFunc, onData func([]byte)) error {
	lines := make(chan sseLine, 16)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		reader := bufio.NewReaderSize(body, 64*1024)
		for {
			line, err := reader.ReadBytes('\n')
			select {
			case lines <- sseLine{data: line, err: err}:
			case <-stop:
				return
			}
			if err != nil {
				return
			}
		}
	}()

	interval := keepAliveInterval()
	idle := time.NewTimer(interval)
	defer idle.Stop()
	gone := clientGone(c)
	betweenEvents := true

	for {
		select {
		case line := <-lines:
			if len(line.data) > 0 {
				if bytes.HasPrefix(line.data, []byte("data:")) {
					onData(bytes.TrimSpace(line.data[5:]))
				}
				if _, err := c.Writer.Write(line.data); err != nil {
					cancel()
					return err
				}
				betweenEvents = len(bytes.TrimSpace(line.data)) == 0
				if betweenEvents {
					c.Writer.Flush()
				}
			}
			if line.err != nil {
				c.Writer.Flush()
				if errors.Is(line.err, io.EOF) || errors.Is(line.err, context.Canceled) {
					return nil
				}
				return line.err
			}
			if !idle.Stop() {
				select {
				case <-idle.C:
				default:
				}
			}
			idle.Reset(interval)
		case <-idle.C:
			// never inside an event: a comment line there would split it
			if betweenEvents {
				if err := writeKeepAlive(c); err != nil {
					cancel()
					return err
				}
			}
			idle.Reset(interval)
		case <-gone:
			cancel()
			return context.Canceled
		}
	}
}

// wholeKeepAliveDelay: an answer returned all at once (an API request
// without streaming) gets the 200 status and spaces after this long (19.94).
var wholeKeepAliveDelay = 20 * time.Second

// waitWhole runs work in the background and keeps the client's connection
// open while it runs (19.94). A request without streaming can take minutes
// (Claude Fable reading 600K tokens, then thinking); nothing reached the
// client meanwhile, so Cloudflare cut it at 100 s: the client got a 524 and
// usually asked again, and the provider billed every try for what it had
// read, with nothing delivered or recorded. After wholeKeepAliveDelay the 200 status and a JSON
// content type go out, and a space every keepAliveInterval (JSON may begin
// with spaces). Answers and errors that come back sooner keep their own
// status. If the client goes away, cancel (when given) stops the work;
// waitWhole still waits for it to return. It reports whether the status
// was sent.
func waitWhole(c *gin.Context, cancel context.CancelFunc, work func()) bool {
	done := make(chan struct{})
	go func() {
		defer close(done)
		work()
	}()
	first := time.NewTimer(wholeKeepAliveDelay)
	defer first.Stop()
	var ticker *time.Ticker
	var tick <-chan time.Time
	defer func() {
		if ticker != nil {
			ticker.Stop()
		}
	}()
	gone := clientGone(c)
	committed := false
	space := func() {
		if _, err := c.Writer.Write([]byte(" ")); err == nil {
			c.Writer.Flush()
		}
	}
	for {
		select {
		case <-done:
			return committed
		case <-first.C:
			c.Header("Content-Type", "application/json")
			c.Header("X-Accel-Buffering", "no")
			c.Status(http.StatusOK)
			space()
			committed = true
			ticker = time.NewTicker(keepAliveInterval())
			tick = ticker.C
		case <-tick:
			space()
		case <-gone:
			gone = nil
			if cancel != nil {
				cancel()
			}
		}
	}
}

// writeWhole sends an answer returned all at once: with its own status, or,
// when waitWhole already sent 200 and spaces, as the rest of the body.
func writeWhole(c *gin.Context, committed bool, status int, contentType string, data []byte) {
	if !committed {
		c.Data(status, contentType, data)
		return
	}
	_, _ = c.Writer.Write(data)
	c.Writer.Flush()
}

// writeWholeJSON is writeWhole for a value sent as JSON.
func writeWholeJSON(c *gin.Context, committed bool, status int, v interface{}) {
	if !committed {
		c.JSON(status, v)
		return
	}
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	writeWhole(c, true, status, "application/json", data)
}

// readWholeBody reads an answer returned all at once while waitWhole keeps
// the connection open, and hands back a body that replays it (with the read
// error, if any, at the end).
func readWholeBody(body io.ReadCloser) io.ReadCloser {
	data, err := io.ReadAll(io.LimitReader(body, 64<<20))
	_ = body.Close()
	var rest io.Reader = bytes.NewReader(data)
	if err != nil {
		rest = io.MultiReader(rest, errorReader{err})
	}
	return io.NopCloser(rest)
}

type errorReader struct{ err error }

func (r errorReader) Read([]byte) (int, error) { return 0, r.err }
