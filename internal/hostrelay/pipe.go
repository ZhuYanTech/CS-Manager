// Package hostrelay multiplexes model calls and workspace lifecycle commands
// over the private stdin/stdout of one WSL process. Neither side opens a TCP
// listener. Only public model identifiers and the requested data cross it.
package hostrelay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"os/exec"
	"sync"
	"time"
)

type Command struct {
	Action   string
	Model    string
	Provider string
}

type Reply struct {
	URL   string
	Error string
}

const control = "/manager/session"

var errPipe = errors.New("与 WSL2 自定义工作区的连接已断开，请重新打开。")

// The two pipe ends are a single local HTTP/2 connection, with independent
// request cancellation and concurrent streaming responses.
type pipe struct {
	io.ReadCloser
	io.WriteCloser
	once sync.Once
	done chan struct{}
}

func newPipe(r io.ReadCloser, w io.WriteCloser) *pipe {
	return &pipe{ReadCloser: r, WriteCloser: w, done: make(chan struct{})}
}
func (p *pipe) Close() error {
	p.once.Do(func() { close(p.done); p.WriteCloser.Close(); p.ReadCloser.Close() })
	return nil
}
func (p *pipe) LocalAddr() net.Addr              { return &net.UnixAddr{Name: "stdio", Net: "pipe"} }
func (p *pipe) RemoteAddr() net.Addr             { return p.LocalAddr() }
func (p *pipe) SetDeadline(time.Time) error      { return nil }
func (p *pipe) SetReadDeadline(time.Time) error  { return nil }
func (p *pipe) SetWriteDeadline(time.Time) error { return nil }

type onePipe struct {
	*pipe
	accepted bool
}

func (l *onePipe) Accept() (net.Conn, error) {
	if !l.accepted {
		l.accepted = true
		return l.pipe, nil
	}
	<-l.done
	return nil, net.ErrClosed
}
func (l *onePipe) Addr() net.Addr { return l.LocalAddr() }

func protocols() *http.Protocols {
	p := new(http.Protocols)
	p.SetUnencryptedHTTP2(true)
	return p
}

type Host struct {
	conn     *pipe
	commands chan Command
	replies  chan Reply
	active   chan struct{}
}

func Start(cmd *exec.Cmd, models http.Handler) (*Host, error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, errPipe
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, errPipe
	}
	if err := cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, errPipe
	}
	h := serve(newPipe(out, in), models)
	go func() { <-h.conn.done; _ = cmd.Wait() }()
	return h, nil
}

func serve(conn *pipe, models http.Handler) *Host {
	h := &Host{conn: conn, commands: make(chan Command), replies: make(chan Reply), active: make(chan struct{}, 1)}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != control {
			models.ServeHTTP(w, r)
			return
		}
		switch r.Method {
		case "GET":
			select {
			case c := <-h.commands:
				_ = json.NewEncoder(w).Encode(c)
			case <-r.Context().Done():
			}
		case "POST":
			var reply Reply
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&reply) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			select {
			case h.replies <- reply:
				w.WriteHeader(http.StatusNoContent)
			case <-r.Context().Done():
			}
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	srv := &http.Server{Handler: handler, Protocols: protocols(), MaxHeaderBytes: 32 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	go srv.Serve(&onePipe{pipe: conn})
	return h
}

func (h *Host) Close()                { _ = h.conn.Close() }
func (h *Host) Done() <-chan struct{} { return h.conn.done }

func (h *Host) Call(ctx context.Context, cmd Command) (string, error) {
	// A second command must be able to time out while the first one still
	// owns the reply stream. Abandoning a queued call leaves that stream intact.
	select {
	case h.active <- struct{}{}:
		defer func() { <-h.active }()
	case <-h.conn.done:
		return "", errPipe
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	select {
	case h.commands <- cmd:
	case <-ctx.Done():
		return "", ctx.Err()
	case <-h.conn.done:
		return "", errPipe
	}
	select {
	case result := <-h.replies:
		if result.Error != "" {
			return "", errors.New(result.Error)
		}
		return result.URL, nil
	case <-h.conn.done:
		return "", errPipe
	case <-ctx.Done():
		h.Close() // A late reply must never be paired with a later command.
		return "", ctx.Err()
	}
}

// Run is the Linux end. The workspace can send only the three model routes,
// never the supervisor's control requests or an arbitrary host-side URL.
func Run(ctx context.Context, in io.ReadCloser, out io.WriteCloser, dispatch func(context.Context, Command, http.Handler) Reply) error {
	p := newPipe(in, out)
	defer p.Close()
	transport := &http.Transport{Protocols: protocols(), DialContext: func(context.Context, string, string) (net.Conn, error) { return p, nil }}
	cc, err := transport.NewClientConn(ctx, "http", "manager:80")
	if err != nil {
		return errPipe
	}
	defer cc.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-p.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	proxy := &httputil.ReverseProxy{Transport: cc, FlushInterval: -1, ErrorLog: log.New(io.Discard, "", 0), Rewrite: func(r *httputil.ProxyRequest) {
		r.Out.URL.Scheme = "http"
		r.Out.URL.Host = "manager"
		r.Out.Host = "manager"
		r.Out.Header = http.Header{"Content-Type": {"application/json"}}
	}}
	// Match exactly. ServeMux would also accept HEAD for a GET route and
	// redirect non-canonical paths. Never proxy alternate URL encodings.
	models := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawPath == "" && r.URL.Opaque == "" {
			switch r.Method + " " + r.URL.Path {
			case "GET /v1/models", "POST /v1/messages", "POST /v1/messages/count_tokens":
				proxy.ServeHTTP(w, r)
				return
			}
		}
		http.NotFound(w, r)
	})
	for {
		req, _ := http.NewRequestWithContext(ctx, "GET", "http://manager"+control, nil)
		res, err := cc.RoundTrip(req)
		if err != nil {
			return errPipe
		}
		var cmd Command
		err = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&cmd)
		res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK {
			return errPipe
		}
		result := dispatch(ctx, cmd, models)
		b, err := json.Marshal(result)
		if err != nil {
			return errPipe
		}
		req, _ = http.NewRequestWithContext(ctx, "POST", "http://manager"+control, bytes.NewReader(b))
		res, err = cc.RoundTrip(req)
		if err != nil {
			return errPipe
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNoContent {
			return errPipe
		}
	}
}
