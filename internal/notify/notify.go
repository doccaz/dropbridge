// Package notify tells the administrator about things that happen: files arrived or were taken, a link was opened for
// the first time, a quota or the disk is full. It posts to one webhook address (Slack, Discord, ntfy or a generic JSON
// receiver) and is built so that it can never hurt a transfer: delivery is asynchronous, the queue is bounded and
// drops when full, every attempt has a timeout, and a bulk transfer becomes one message.
//
// The webhook address is a secret (Slack and Discord put the token in it). It is never returned, never logged and
// never put in an error. The admin can change it at runtime through a Switch; the server keeps it in its settings
// (plain text: it has to be sent) and exposes only whether notifications are on and the format. The text of a message contains only a link's label, file names and counts, never a link's
// address or token; file names come from customers, so every format neutralises them.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
)

type Kind string

const (
	Upload    Kind = "upload"
	Download  Kind = "download"
	FirstOpen Kind = "first_open"
	UsedUp    Kind = "used_up"
	QuotaFull Kind = "quota_full"
	LowDisk   Kind = "low_disk"
	Test      Kind = "test"
)

// Event is what happened. There is deliberately no field for a link's token or path.
type Event struct {
	Kind   Kind
	LinkID int64
	Link   string   // the link's label
	Detail string   // a share name (LowDisk)
	Names  []string // file names (Upload, Download); only the first few are shown
	Count  int
	Bytes  int64
}

type Config struct {
	URL     string
	Format  string // auto, slack, discord, ntfy, json
	Window  time.Duration
	Timeout time.Duration
	Queue   int
	Client  *http.Client
	Logf    func(format string, args ...any)
}

type Notifier struct {
	cfg    Config
	format string
	target string

	mu      sync.Mutex
	closed  bool
	pending map[batchKey]*batch
	queue   chan Event
	done    chan struct{}
}

// batchKey keeps what one link sent apart from what was taken from it.
type batchKey struct {
	link int64
	kind Kind
}

type batch struct {
	ev    Event
	timer *time.Timer
}

func detect(u *url.URL) string {
	h := strings.ToLower(u.Hostname())
	switch {
	case h == "hooks.slack.com":
		return "slack"
	case (h == "discord.com" || h == "discordapp.com") && strings.HasPrefix(u.Path, "/api/webhooks/"):
		return "discord"
	case h == "ntfy.sh":
		return "ntfy"
	}
	return "json"
}

// New returns nil, nil when no address is configured.
func New(c Config) (*Notifier, error) {
	if c.URL == "" {
		return nil, nil
	}
	u, err := url.Parse(c.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, errors.New("the notification address must be an http or https URL")
	}
	format := strings.ToLower(c.Format)
	if format == "" || format == "auto" {
		format = detect(u)
	}
	switch format {
	case "slack", "discord", "ntfy", "json":
	default:
		return nil, fmt.Errorf("unknown notification format %q (use auto, slack, discord, ntfy or json)", c.Format)
	}
	if c.Window <= 0 {
		c.Window = 10 * time.Second
	}
	if c.Timeout <= 0 {
		c.Timeout = 5 * time.Second
	}
	if c.Queue <= 0 {
		c.Queue = 64
	}
	if c.Client == nil {
		c.Client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	if c.Logf == nil {
		c.Logf = func(string, ...any) {}
	}
	n := &Notifier{cfg: c, format: format, target: c.URL, pending: map[batchKey]*batch{}, queue: make(chan Event, c.Queue), done: make(chan struct{})}
	go n.run()
	return n, nil
}

// Describe names the format ("slack"), never the address. Empty for a nil notifier.
func (n *Notifier) Describe() string {
	if n == nil {
		return ""
	}
	return n.format
}

// Notify never blocks and never fails. Uploads and downloads are gathered per link for a short window and sent as one message.
func (n *Notifier) Notify(e Event) {
	if n == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return
	}
	if e.Kind != Upload && e.Kind != Download {
		n.enqueueLocked(e)
		return
	}
	key := batchKey{e.LinkID, e.Kind}
	b := n.pending[key]
	if b == nil {
		b = &batch{ev: Event{Kind: e.Kind, LinkID: e.LinkID, Link: e.Link}}
		b.timer = time.AfterFunc(n.cfg.Window, func() { n.flush(key) })
		n.pending[key] = b
	}
	b.ev.Count += max(e.Count, 1)
	b.ev.Bytes += e.Bytes
	for _, name := range e.Names {
		if len(b.ev.Names) < 3 {
			b.ev.Names = append(b.ev.Names, name)
		}
	}
}

func (n *Notifier) flush(key batchKey) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if b := n.pending[key]; b != nil {
		delete(n.pending, key)
		if !n.closed {
			n.enqueueLocked(b.ev)
		}
	}
}

func (n *Notifier) enqueueLocked(e Event) {
	select {
	case n.queue <- e:
	default:
		n.cfg.Logf("notify: queue full, dropped a %s notification", e.Kind)
	}
}

func (n *Notifier) run() {
	defer close(n.done)
	for e := range n.queue {
		ctx, cancel := context.WithTimeout(context.Background(), n.cfg.Timeout)
		if err := n.Send(ctx, e); err != nil {
			n.cfg.Logf("notify: %v", err)
		}
		cancel()
	}
}

// Close sends what is still waiting (a restart must not lose the last batch) and stops, waiting at most wait.
func (n *Notifier) Close(wait time.Duration) {
	if n == nil {
		return
	}
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		return
	}
	for id, b := range n.pending {
		b.timer.Stop()
		n.enqueueLocked(b.ev)
		delete(n.pending, id)
	}
	n.closed = true
	close(n.queue)
	n.mu.Unlock()
	select {
	case <-n.done:
	case <-time.After(wait):
	}
}

// Send delivers one event now and reports the outcome; the error never contains the address.
func (n *Notifier) Send(ctx context.Context, e Event) error {
	if n == nil {
		return errors.New("notifications are not configured")
	}
	body, hdr := render(n.format, e, time.Now())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.target, bytes.NewReader(body))
	if err != nil {
		return errors.New("cannot build the notification request")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := n.cfg.Client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // a *url.Error prints the whole address
		}
		return fmt.Errorf("delivery failed: %s", n.redact(err.Error()))
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("the receiver answered %d", resp.StatusCode)
	}
	return nil
}

// redact removes the address, and the parts of it that carry the secret, from a message.
func (n *Notifier) redact(s string) string {
	u, err := url.Parse(n.target)
	if err != nil {
		return "<hidden>"
	}
	for _, secret := range []string{n.target, u.String(), u.RawQuery, strings.Trim(u.Path, "/"), u.EscapedPath(), u.User.String()} {
		if len(secret) > 3 {
			s = strings.ReplaceAll(s, secret, "<hidden>")
		}
	}
	return s
}

// clean makes customer-supplied text safe to show anywhere: control characters and line breaks go, length is capped.
func clean(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == ' ' || r == ' ' || unicode.IsControl(r):
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if r := []rune(out); len(r) > 80 {
		out = string(r[:80]) + "…"
	}
	return out
}

func human(n int64) string {
	const k = 1024
	if n < k {
		return fmt.Sprintf("%d B", n)
	}
	f, u := float64(n), []string{"KiB", "MiB", "GiB", "TiB"}
	i := -1
	for f >= k && i < len(u)-1 {
		f /= k
		i++
	}
	return fmt.Sprintf("%.1f %s", f, u[i])
}

func label(e Event) string {
	if l := clean(e.Link); l != "" {
		return `"` + l + `"`
	}
	return fmt.Sprintf("link #%d", e.LinkID)
}

// text is the human message; it contains no markup of its own, only cleaned customer text.
func text(e Event) string {
	switch e.Kind {
	case Upload, Download:
		var names []string
		for _, n := range e.Names {
			names = append(names, clean(n))
		}
		what := "1 file"
		if e.Count > 1 {
			what = fmt.Sprintf("%d files", e.Count)
		}
		verb := "uploaded to"
		if e.Kind == Download {
			verb = "downloaded from"
		}
		msg := fmt.Sprintf("%s (%s) %s %s", what, human(e.Bytes), verb, label(e))
		if len(names) > 0 {
			msg += ": " + strings.Join(names, ", ")
			if e.Count > len(names) {
				msg += fmt.Sprintf(" and %d more", e.Count-len(names))
			}
		}
		return msg
	case FirstOpen:
		return label(e) + " was opened for the first time"
	case UsedUp:
		return "The download limit of " + label(e) + " is used up; it will serve no more downloads"
	case QuotaFull:
		return "The upload quota of " + label(e) + " is used up; uploads to it are refused"
	case LowDisk:
		return "Disk space is low on " + `"` + clean(e.Detail) + `": customers' uploads are being refused`
	case Test:
		return "Test notification from dropbridge"
	}
	return string(e.Kind)
}

func escapeSlack(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func render(format string, e Event, now time.Time) ([]byte, map[string]string) {
	msg := text(e)
	switch format {
	case "slack":
		b, _ := json.Marshal(map[string]string{"text": "dropbridge: " + escapeSlack(msg)})
		return b, map[string]string{"Content-Type": "application/json"}
	case "discord":
		c := "dropbridge: " + msg
		if r := []rune(c); len(r) > 1900 {
			c = string(r[:1900])
		}
		b, _ := json.Marshal(map[string]any{"content": c, "allowed_mentions": map[string]any{"parse": []string{}}})
		return b, map[string]string{"Content-Type": "application/json"}
	case "ntfy":
		tag := "inbox_tray"
		if e.Kind == Download {
			tag = "outbox_tray"
		}
		return []byte(msg), map[string]string{"Content-Type": "text/plain; charset=utf-8", "Title": "dropbridge", "Tags": tag}
	}
	files := []string{}
	for _, n := range e.Names {
		files = append(files, clean(n))
	}
	b, _ := json.Marshal(map[string]any{"event": string(e.Kind), "link": clean(e.Link), "linkId": e.LinkID, "files": files,
		"count": e.Count, "bytes": e.Bytes, "time": now.UTC().Format(time.RFC3339), "text": msg})
	return b, map[string]string{"Content-Type": "application/json"}
}
