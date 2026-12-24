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
	"syscall"
	"time"
)

const (
	maxJSON  = 4 << 20
	maxAudio = 64 << 20
)

// Client calls one kind of server, trying each URL in order.
type Client struct {
	name  string
	urls  []string
	token string
	http  *http.Client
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

// NewClient returns a client for the servers at urls. The name appears in errors.
func NewClient(name string, urls []string, token string) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// A Mac that is asleep should not hold up a turn for long.
	transport.DialContext = (&net.Dialer{Timeout: 3 * time.Second, Control: onlyPrivate}).DialContext
	transport.Proxy = nil
	clean := make([]string, 0, len(urls))
	for _, u := range urls {
		clean = append(clean, strings.TrimRight(u, "/"))
	}
	return &Client{name: name, urls: clean, token: token,
		http: &http.Client{Transport: transport, Timeout: 2 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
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

// Speak asks Mouthpiece for a WAV clip of text. Language is "en" or "ko".
func (c *Client) Speak(ctx context.Context, text, language string) ([]byte, error) {
	body, err := json.Marshal(map[string]string{"text": text, "language": language, "format": "wav"})
	if err != nil {
		return nil, err
	}
	return c.do(ctx, http.MethodPost, "/v1/speak", "application/json", body, maxAudio)
}

// Check confirms that a server answers and accepts the token.
func (c *Client) Check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := c.do(ctx, http.MethodGet, "/v1/info", "", nil, maxJSON)
	return err
}

// do tries the next server on a 503 or no answer, and not on other errors.
func (c *Client) do(ctx context.Context, method, path, contentType string, body []byte, limit int64) ([]byte, error) {
	if len(c.urls) == 0 {
		return nil, fmt.Errorf("%s: no server is configured", c.name)
	}
	var failures []error
	for _, base := range c.urls {
		data, err := c.once(ctx, method, base+path, contentType, body, limit)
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

func (c *Client) once(ctx context.Context, method, url, contentType string, body []byte, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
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
	return nil, apiErr
}
