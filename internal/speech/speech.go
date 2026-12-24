// Package speech calls the Earshot (speech to text) and Mouthpiece (text to
// speech) servers. Both have the same authentication, error and failover rules.
package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/netip"
	"net/textproto"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	maxJSON  = 4 << 20
	maxAudio = 64 << 20
)

// Client calls one kind of server, trying each URL in order.
type Client struct {
	name string
	http *http.Client

	mu sync.Mutex
	to Target
}

// Target is where a client sends its requests.
type Target struct {
	URLs  []string
	Token func() (string, error) // asked for each request; nil for none
	Voice string                 // of Mouthpiece; empty for its default
}

var tailnet = []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("fd7a:115c:a1e0::/48")}

func private(a netip.Addr) bool {
	return a.IsLoopback() || a.IsPrivate() || tailnet[0].Contains(a) || tailnet[1].Contains(a)
}

// onlyPrivate keeps speech and tokens on this computer, the local network or
// the tailnet, whatever a server's name resolves to.
func onlyPrivate(_, address string, _ syscall.RawConn) error {
	a, err := netip.ParseAddrPort(address)
	if err != nil || !private(a.Addr().Unmap()) {
		return errors.New("speech servers must be on a private network")
	}
	return nil
}

// NewClient returns a client. The name, Earshot or Mouthpiece, appears in errors.
func NewClient(name string, to Target) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// A Mac that is asleep should not hold up a turn for long.
	transport.DialContext = (&net.Dialer{Timeout: 3 * time.Second, Control: onlyPrivate}).DialContext
	transport.Proxy = nil
	return &Client{name: name, to: to,
		http: &http.Client{Transport: transport, Timeout: 2 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Use changes the target from the next request on.
func (c *Client) Use(to Target) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.to = to
}

func (c *Client) target() Target {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.to
}

// Error is an error response from a server.
type Error struct {
	Server  string
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s (%s)", e.Server, e.Message, e.Code)
}

// Transcript is the part of Earshot's response that Shotcaller uses.
type Transcript struct {
	Text      string  `json:"text"`
	Language  string  `json:"language"`
	Duration  float64 `json:"duration_s"`
	ElapsedMS int64   `json:"elapsed_ms"`
}

// Transcribe sends a WAV clip to Earshot. An empty language means automatic.
func (c *Client) Transcribe(ctx context.Context, wav []byte, language string) (Transcript, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="file"; filename="speech.wav"`)
	header.Set("Content-Type", "audio/wav")
	part, err := form.CreatePart(header)
	if err != nil {
		return Transcript{}, err
	}
	if _, err := part.Write(wav); err != nil {
		return Transcript{}, err
	}
	if language != "" {
		if err := form.WriteField("language", language); err != nil {
			return Transcript{}, err
		}
	}
	if err := form.Close(); err != nil {
		return Transcript{}, err
	}
	data, err := c.do(ctx, http.MethodPost, "/v1/transcribe", form.FormDataContentType(), body.Bytes(), maxJSON)
	if err != nil {
		return Transcript{}, err
	}
	var out Transcript
	if err := json.Unmarshal(data, &out); err != nil {
		return Transcript{}, fmt.Errorf("%s: unreadable response: %w", c.name, err)
	}
	return out, nil
}

// Speak asks Mouthpiece for a WAV clip of text. Language is a code such as "en".
func (c *Client) Speak(ctx context.Context, text, language string) ([]byte, error) {
	request := map[string]string{"text": text, "language": language, "format": "wav"}
	if voice := c.target().Voice; voice != "" {
		request["voice"] = voice
	}
	body, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	return c.do(ctx, http.MethodPost, "/v1/speak", "application/json", body, maxAudio)
}

// ErrOther means that something else answers at the address.
var ErrOther = errors.New("another kind of server answered")

// Health asks the server at an address for its version. It sends no token, so
// it is fit for an address that nobody has chosen yet.
func Health(ctx context.Context, base string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	c := NewClient("server", Target{URLs: []string{base}})
	defer c.http.CloseIdleConnections()
	data, err := c.do(ctx, http.MethodGet, "/healthz", "", nil, 64)
	if err != nil {
		return "", err
	}
	version, ok := strings.CutPrefix(string(data), "ok ")
	if version = strings.TrimSpace(version); !ok || version == "" || strings.ContainsFunc(version, func(r rune) bool { return r < ' ' || r > '~' }) {
		return "", ErrOther
	}
	return version, nil
}

// Languages says which languages the server in use knows, as codes such as en.
func (c *Client) Languages(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	data, err := c.do(ctx, http.MethodGet, "/v1/info", "", nil, maxJSON)
	if err != nil {
		return nil, err
	}
	var info struct{ Languages []string }
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, fmt.Errorf("%s: unreadable response: %w", c.name, err)
	}
	return info.Languages, nil
}

// Check confirms that a server of the right kind answers and accepts the token.
func (c *Client) Check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	data, err := c.do(ctx, http.MethodGet, "/v1/info", "", nil, maxJSON)
	if err != nil {
		return err
	}
	// Both servers have this page. Only Mouthpiece has voices.
	var info struct{ Voices []string }
	if json.Unmarshal(data, &info) != nil {
		return fmt.Errorf("%s: %w", c.name, ErrOther)
	}
	if (c.name == "Mouthpiece") != (len(info.Voices) > 0) {
		return fmt.Errorf("%s: %w. Are the addresses of Earshot and Mouthpiece swapped?", c.name, ErrOther)
	}
	return nil
}

// do tries the next server on a 503 or no answer, and not on other errors.
func (c *Client) do(ctx context.Context, method, path, contentType string, body []byte, limit int64) ([]byte, error) {
	to := c.target()
	if len(to.URLs) == 0 {
		return nil, fmt.Errorf("%s: no server is configured", c.name)
	}
	token := ""
	if to.Token != nil {
		var err error
		if token, err = to.Token(); err != nil {
			return nil, fmt.Errorf("%s: the token can't be read: %w", c.name, err)
		}
	}
	var failures []error
	for _, base := range to.URLs {
		data, err := c.once(ctx, method, strings.TrimRight(base, "/")+path, token, contentType, body, limit)
		if err == nil {
			return data, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var apiErr *Error
		if errors.As(err, &apiErr) && apiErr.Status != http.StatusServiceUnavailable {
			return nil, err
		}
		failures = append(failures, err)
	}
	return nil, errors.Join(failures...)
}

func (c *Client) once(ctx context.Context, method, url, token, contentType string, body []byte, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.name, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.name, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: response is too large", c.name)
	}
	if res.StatusCode == http.StatusOK {
		return data, nil
	}
	var wrapped struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	apiErr := &Error{Server: c.name, Status: res.StatusCode, Code: "http_error", Message: res.Status}
	if json.Unmarshal(data, &wrapped) == nil && wrapped.Error.Code != "" {
		apiErr.Code, apiErr.Message = wrapped.Error.Code, wrapped.Error.Message
	}
	if token != "" { // a server could repeat it
		apiErr.Code = strings.ReplaceAll(apiErr.Code, token, "…")
		apiErr.Message = strings.ReplaceAll(apiErr.Message, token, "…")
	}
	return nil, apiErr
}
